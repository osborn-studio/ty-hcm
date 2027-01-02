// 图45页面真实查询、授权目录和回查，替换网络与框架表格。
import { createApp, nextTick } from 'vue';

import { mount as mountView } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import List from './exit-list.vue';

const port = vi.hoisted(() => ({
  scopes: vi.fn(),
  caps: vi.fn(),
  list: vi.fn(),
  grid: vi.fn(),
  reload: vi.fn(),
  query: vi.fn(),
  clear: vi.fn(),
}));
vi.mock('ant-design-vue', () => ({ notification: { info: vi.fn() } }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('./situation.vue', () => ({ default: { template: '<div/>' } }));
// 只观察框架接收的查询与回读。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: (config: object) => {
    port.grid(config);
    return [
      {
        template:
          '<div><slot name="toolbar-tools"/><slot name="actions" :row="{actions:[\'QUERY\']}"/></div>',
      },
      {
        reload: port.reload,
        query: port.query,
        grid: { remove: vi.fn() },
        setGridOptions: vi.fn(),
      },
    ];
  },
}));
vi.mock('#/api', () => ({
  personnelApi: { PersonnelCapabilities: port.caps },
  usePersonnel: (clear: () => void) => {
    port.clear(clear);
    return {
      entry: { ListEntryPosts: port.scopes },
      roster: { PersonnelCapabilities: port.caps },
      exit: { ListPersonnelExits: port.list },
    };
  },
  personnelFailure: (error: { code: number }) => error.code,
  personnelLabel: (_: string, value: string) => value,
  personnelMessage: () => '读取失败',
  personnelPaging: (paging: object) => paging,
}));
vi.mock('#/views/app/personnel/shared', () => ({
  personnelGrid: (_columns: unknown, load: unknown) => ({ load }),
  PersonnelTag: { template: '<div/>' },
}));
// 保留页签及工具栏交互，清单外壳另有测试。
vi.mock('#/views/app/workflow/tickets', async () => ({
  ...(await import('../workflow/tickets/progress')),
  ...(await import('../workflow/tickets/rows')),
  ...(await import('../workflow/tickets/text')),
  DueMark: {
    props: ['day', 'today'],
    template: '<em>{{day}}/{{today}}</em>',
  },
  RowActions: {
    emits: ['choose'],
    props: ['actions'],
    template:
      '<button v-for="x in actions" :key="x.key" @click="$emit(\'choose\', x.key)">{{x.label}}</button>',
  },
  TicketFrame: {
    props: ['message', 'rows', 'title'],
    template:
      '<div><h1>{{title}}</h1><p>{{message}}</p><slot/><slot name="actions"/><slot name="query"/><ul><slot v-for="row in rows" name="row" :row="row"/></ul></div>',
  },
  TicketQuery: {
    props: ['schema'],
    template: '<div>{{JSON.stringify(schema)}}</div>',
  },
  TicketState: { template: '<div/>' },
}));
beforeEach(() => {
  vi.clearAllMocks();
  port.caps.mockResolvedValue({ items: [{ action: 'exit' }] });
  port.scopes.mockRejectedValue({ code: 403 });
  port.list.mockResolvedValue({
    snapshot: 's',
    items: [{ staffNo: '001' }],
    total: '1',
  });
});

// 完整姓名与工号由真实查询构造。
function mount() {
  const host = document.createElement('div');
  const app = createApp(List);
  app.component('AButton', { template: '<button><slot/></button>' });
  app.mount(host);
  const load = port.grid.mock.calls[0]?.[0].gridOptions.load;
  return { host, app, load };
}

// 只有离职授权时不能调用入职目录导致整页拒绝。
it('只有离职权限仍可查看列表和办理，不读取入职岗位', async () => {
  const { app, host, load } = mount();
  const first = await load({ paging: { page: 1, pageSize: 20 } });
  expect(first.items[0].staffNo).toBe('001');
  expect(port.scopes).not.toHaveBeenCalled();
  await nextTick();
  expect(host.textContent).toContain('personnelExit.start');
  await load({ paging: { page: 2, pageSize: 20 } });
  expect(port.list).toHaveBeenLastCalledWith({
    page: 2,
    pageSize: 20,
    snapshot: 's',
  });
  app.unmount();
});

// 查询结果必须回读服务端，不能展示旧摘要当成新结果。
it('查询结果触发列表重读，不重发任何命令', async () => {
  const { app, host } = mount();
  host.querySelector('button')?.click();
  expect(port.query).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 收回权限后写明原因，不能写成没有离职单。
it('失权后写没有权限', async () => {
  const { app, host, load } = mount();
  await load({ paging: { page: 1, pageSize: 20 } });
  port.clear.mock.calls.at(-1)?.[0]();
  await nextTick();
  expect(host.querySelector('p')?.textContent).toBe('personnel.denied');
  app.unmount();
});

// 离职授权给出的公司门店组合。
const scope = {
  company: 'a',
  companyName: '合成甲公司',
  store: '001',
  storeName: '合成一店',
};

// 目录授权以离职列表本身返回的组合为准。
it('离职获权的公司和门店直接进入查询选项', async () => {
  port.list.mockResolvedValueOnce({
    scopes: [scope],
    snapshot: 's',
    items: [],
    total: '0',
  });
  const { app, host, load } = mount();
  await load({ paging: { page: 1, pageSize: 20 } });
  await nextTick();
  expect(host.textContent).toContain('合成甲公司');
  expect(host.textContent).toContain('合成一店');
  app.unmount();
});

// 发起入口被拒不能清除独立授权的确认离职行。
it('没有发起资格仍可读到授权的离职确认动作', async () => {
  port.caps.mockRejectedValueOnce({ code: 403 });
  const row = { staffNo: '001', actions: ['CONFIRM_EXIT'] };
  port.list.mockResolvedValueOnce({ items: [row], total: '1' });
  const { app, host, load } = mount();
  const result = await load({ paging: { page: 1, pageSize: 20 } });
  expect(result.items).toMatchObject([row]);
  expect(host.textContent).not.toContain('personnelExit.start');
  app.unmount();
});

// 网络失败不视为没有发起权，列表自身的拒绝也不能放行。
it.each([503, 401, 404])('发起资格查询失败 %i 时不加载行', async (code) => {
  port.caps.mockRejectedValueOnce({ code });
  const { app, host, load } = mount();
  const result = await load({ paging: { page: 1, pageSize: 20 } });
  expect(result.items).toEqual([]);
  expect(host.textContent).not.toContain('personnelExit.start');
  app.unmount();
});

// Vxe 全局单行显示会盖过列配置，截掉改期申请的日期和状态。
it('原定日期和在办改期并列时允许表格按内容撑高', () => {
  const { app } = mount();
  expect(port.grid.mock.calls[0]?.[0].gridOptions.showOverflow).toBe(false);
  app.unmount();
});

// 手机清单用同一批行，挂载后读一次再看。
async function phone(row: object, counts: object = {}) {
  port.list.mockResolvedValueOnce({ counts, items: [row], total: '1' });
  const view = mountView(List, { global: { stubs: { AButton: true } } });
  const config = port.grid.mock.lastCall?.[0];
  await config.gridOptions.load({ paging: { page: 1, pageSize: 20 } });
  await nextTick();
  return view;
}

it('标题写还有几件没办完，没给数量时只写页面名字', async () => {
  const row = { employeeName: '合成甲', progress: '待离职' };
  const some = await phone(row, { 已离职: '4', 待离职: '2' });
  expect(some.get('h1').text()).toBe('osMoves.exits.open');
  const none = await phone(row);
  expect(none.get('h1').text()).toBe('personnelExit.title');
});

it('没办完的提醒最后工作日，已离职和已取消不再提醒', async () => {
  const row = {
    businessDay: '2027-01-05',
    effectiveOn: '2027-01-04',
    employeeName: '合成甲',
  };
  const open = await phone({ ...row, progress: '待离职' });
  expect(open.get('li em').text()).toBe('2027-01-04/2027-01-05');
  for (const progress of ['已离职', '已取消']) {
    const done = await phone({ ...row, progress });
    expect(done.get('li em').text()).toBe('/2027-01-05');
  }
});
