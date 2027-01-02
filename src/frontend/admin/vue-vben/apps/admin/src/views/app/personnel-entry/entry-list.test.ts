// 图 10 页面测试，替换表格和网络边界，验证查询、页签、行按钮及清场。
import { createApp, nextTick } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import { rememberDaily } from '#/views/app/personnel/roster-context';

import EntryList from './index.vue';

const port = vi.hoisted(() => ({
  route: { name: 'PersonnelEntry', query: {} },
  detail: vi.fn(),
  daily: vi.fn(),
  query: vi.fn(),
  scopes: vi.fn(),
  caps: vi.fn(),
  clear: vi.fn(),
  grid: vi.fn(),
  reload: vi.fn(),
  columns: vi.fn(),
  remove: vi.fn(),
  pager: { total: 0, currentPage: 1 }, // Vxe 独立于行数据维护分页
  notice: vi.fn(),
}));
// 每次挂载前设置入口，普通列表和名册转入使用同一套路由。
vi.mock('vue-router', () => ({
  useRoute: () => port.route,
  useRouter: () => ({ replace: vi.fn() }),
}));
vi.mock('ant-design-vue', () => ({ notification: { info: port.notice } }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('./entry-action.vue', () => ({ default: { template: '<div />' } }));
vi.mock('./entry-detail.vue', () => ({ default: { template: '<div />' } }));
vi.mock('./entry-filters.vue', () => ({ default: { template: '<div />' } }));
vi.mock('./issue-drawer.vue', () => ({
  default: {
    props: ['former'],
    template: `<button class="finish" @click="$emit('done','002')">{{ former?.employmentNo }}</button>`,
  },
}));
vi.mock('./proxy/index.vue', () => ({
  default: {
    props: ['row'],
    template: '<div>{{row.employeeName}} {{row.actions}}</div>',
  },
}));
// 保留页面实际调用的查询函数和可选字段。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: (options: object) => {
    port.grid(options);
    return [
      {
        template:
          '<div><slot name="toolbar-tools" /><slot name="empty" /></div>',
      },
      {
        setGridOptions: port.columns,
        reload: port.reload,
        grid: {
          remove: port.remove,
          getProxyInfo: () => ({ pager: port.pager }),
        },
      },
    ];
  },
}));
vi.mock('#/api', () => ({
  onPersonnelClear: vi.fn(),
  personnelApi: { PersonnelCapabilities: port.caps },
  usePersonnel: (clear: () => void) => {
    port.clear(clear);
    return {
      entry: { ListPersonnelEntries: port.query, ListEntryPosts: port.scopes },
      roster: {
        DetailDaily: port.detail,
        ListDaily: port.daily,
      },
    };
  },
  personnelFailure: (error: { code: number }) => error.code,
  // 读取要直说没读到，只有提交才叫人先核对。
  personnelMessage: (_: unknown, silent?: string) =>
    silent === 'failed' ? '读取未成功' : '先核对',
  personnelPaging: (page: object) => page,
}));
// 分页由 Vxe 代理传入，不使用全局缓存。
vi.mock('#/views/app/personnel/shared', () => ({
  personnelGrid: (_columns: unknown, load: unknown) => ({ load }),
  PersonnelList: {
    template:
      '<section><slot name="actions"/><slot name="query"/><slot/></section>',
  },
  PersonnelState: {
    props: ['message', 'state'],
    template: '<p class="blank">{{ state }} {{ message }}</p>',
  },
  PersonnelTag: { template: '<div />' },
}));

beforeEach(() => {
  vi.clearAllMocks();
  port.route.query = {};
  port.caps.mockResolvedValue({ items: [{ action: 'entry' }] });
  port.scopes.mockResolvedValue({
    scopes: [
      {
        company: '甲',
        companyName: '甲公司',
        editable: ['company', 'store', 'start'],
        store: '0001',
        storeName: '甲店',
      },
    ],
  });
});

// 模拟已授权表单，独立验证撤权和跨页。
function mount() {
  const host = document.createElement('div');
  const app = createApp(EntryList);
  app.component('ATag', { template: '<span><slot/></span>' });
  app.component('AButton', { template: '<button><slot/></button>' });
  app.component('ASpace', { template: '<div><slot/></div>' });
  app.mount(host);
  const load = port.grid.mock.calls[0]?.[0].gridOptions.load;
  return {
    app,
    host,
    load: (page: number) => load({ paging: { page, pageSize: 20 } }),
  };
}

// 使用真实花名册定位和返聘组件，只在网络及抽屉边界替换实现。
it('从花名册重新入职进来自动打开所选员工的发起抽屉', async () => {
  const key = '原行';
  const query = { day: '2026-12-01', snapshot: '原快照' };
  rememberDaily('rehire', query, key);
  port.route.query = { kind: 'rehire', key };
  port.query.mockResolvedValueOnce({ items: [] });
  port.daily.mockResolvedValueOnce({ day: '2026-12-12' });
  port.detail.mockResolvedValueOnce({
    snapshot: query.snapshot,
    items: [{ key, employmentNo: '0007' }],
  });
  // 授权到达后应自动带入原工作，不能先显示空白抽屉。
  const page = mount();
  expect(page.host.querySelector('.finish')).toBeNull();
  await page.load(1);
  await vi.waitFor(() => {
    expect(page.host.querySelector('.finish')?.textContent).toBe('0007');
  });
  expect(port.detail).toHaveBeenCalledWith({ ...query, key });
  page.app.unmount();
});

// 范围切换阻止迟到响应重新展示操作。
it('获权显示发起，清场后迟到的结果不重新显示', async () => {
  const page = mount();
  port.query.mockResolvedValue({
    items: [{ caseId: '002', employeeName: '虚构姓名' }],
    total: '1',
    snapshot: '一',
  });
  await page.load(1);
  await nextTick();
  expect(page.host.textContent).toContain('personnelEntry.issue');
  expect(port.scopes).toHaveBeenCalledWith({ scopesOnly: true });
  const second = page.load(2);
  port.clear.mock.calls[0]?.[0]();
  const late = await second;
  expect(late.items).toEqual([]);
  expect(port.query).toHaveBeenLastCalledWith({
    snapshot: '一',
    page: 2,
    pageSize: 20,
  });
  expect(port.remove).toHaveBeenCalledOnce();
  expect(page.host.textContent).not.toContain('personnelEntry.issue');
  page.app.unmount();
});

// 无权动作不得在请求失败后一并保留。
it('查询失败不允许继续使用上一批发起入口', async () => {
  const page = mount();
  port.query
    .mockResolvedValueOnce({ items: [], total: '0' })
    .mockRejectedValueOnce({ code: 503 });
  await page.load(1);
  await page.load(1);
  await nextTick();
  expect(page.host.textContent).not.toContain('personnelEntry.issue');
  page.app.unmount();
});

// 发起后立即代录，改工资和改回本人按钮仍须来自最新一行。
it('发起后代录接收原单最新开放动作，不借用相邻员工权限', async () => {
  const page = mount();
  port.query.mockResolvedValueOnce({ items: [] }).mockResolvedValueOnce({
    items: [
      { caseId: '001', employeeName: '甲', actions: ['EDIT_JOB'] },
      { caseId: '002', employeeName: '乙', actions: ['BY_SELF'] },
    ],
  });
  await page.load(1);
  page.host.querySelector('button')?.click();
  await nextTick();
  page.host.querySelector<HTMLButtonElement>('.finish')?.click();
  await page.load(1);
  await nextTick();
  expect(page.host.textContent).toContain('BY_SELF');
  expect(page.host.textContent).not.toContain('EDIT_JOB');
  expect(page.host.textContent).toContain('乙');
  page.app.unmount();
});

// 只有可见范围没有填写权时继续保留查询区。
it('公司门店可见但没有可填项时不开放发起', async () => {
  port.scopes.mockResolvedValue({
    scopes: [
      {
        company: '甲',
        companyName: '甲公司',
        store: '1',
        storeName: '甲店',
        editable: [],
      },
    ],
  });
  const page = mount();
  port.query.mockResolvedValueOnce({ items: [] });
  await page.load(1);
  expect(page.host.textContent).not.toContain('personnelEntry.issue');
  page.app.unmount();
});

// 单独读核验遇到撤权时，没有后续列表回包帮助重置分页。
it('核验失权清空原行时同步清除旧页码和总数', async () => {
  const page = mount();
  Object.assign(port.pager, { total: 24, currentPage: 2 });
  port.clear.mock.calls[0]?.[0]();
  expect(port.pager).toEqual({ total: 0, currentPage: 1 });
  page.app.unmount();
});

// 失权时清场会先于失败处理，空白处要写没有权限，不能写成没有符合条件。
it('失权清场后写明没有权限，重新读到后恢复', async () => {
  const page = mount();
  port.clear.mock.calls[0]?.[0]();
  await nextTick();
  expect(page.host.querySelector('.blank')?.textContent).toBe(
    'failed personnel.denied',
  );
  port.query.mockResolvedValueOnce({ items: [], total: '0' });
  await page.load(1);
  await nextTick();
  expect(page.host.querySelector('.blank')?.textContent?.trim()).toBe('empty');
  page.app.unmount();
});

// 只管到岗确认的人没有任何发起能力，待到岗的单据仍要能看到并办理。
it('没有发起权时照常显示列表，只是没有发起按钮', async () => {
  port.caps.mockRejectedValueOnce({ code: 403 });
  port.query.mockResolvedValueOnce({
    items: [{ caseId: '0001', actions: ['ARRIVE'] }],
    total: 1,
  });
  const page = mount();
  expect(await page.load(1)).toMatchObject({ total: 1 });
  await nextTick();
  expect(page.host.querySelectorAll('button')).toHaveLength(0);
  expect(port.scopes).not.toHaveBeenCalled();
  page.app.unmount();
});

// 列表自身被拒或能力查询故障，都不能留下资料。
it.each([401, 503])('能力查询返回 %s 时整页停下', async (code) => {
  port.caps.mockRejectedValueOnce({ code });
  port.query.mockResolvedValueOnce({ items: [{ caseId: '0001' }], total: 1 });
  const page = mount();
  expect(await page.load(1)).toEqual({ items: [], total: 0 });
  page.app.unmount();
});
