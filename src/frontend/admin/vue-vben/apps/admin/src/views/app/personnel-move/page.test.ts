import { nextTick, reactive } from 'vue';

// 异动清单页：标题件数、行操作、顶栏「新建」，网络和表格用替身。
import { mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import MovePage from './index.vue';

const port = vi.hoisted(() => ({
  caps: vi.fn(),
  clear: vi.fn(),
  config: vi.fn(),
  list: vi.fn(),
  replace: vi.fn(),
}));
const route = reactive<{
  fullPath: string;
  name: string;
  query: Record<string, string>;
}>({ fullPath: '/app/personnel/move', name: 'PersonnelMove', query: {} });
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ replace: port.replace }),
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: { count?: number }) =>
    values?.count === undefined ? key : `${key}:${values.count}`,
}));
vi.mock('ant-design-vue', () => ({
  notification: { info: vi.fn(), warning: vi.fn() },
}));
vi.mock('#/api', () => ({
  personnelApi: { PersonnelCapabilities: port.caps },
  personnelFailure: (error: { code: number }) => error.code,
  personnelLabel: (_: string, value: string) => value,
  personnelMessage: () => '读取失败',
  personnelPaging: (paging: object) => paging,
  usePersonnel: (clear: () => void) => {
    port.clear(clear);
    return {
      entry: { ListEntryPosts: async () => ({ scopes: [] }) },
      move: { ListPersonnelMoves: port.list },
    };
  },
}));
// 表格替身：记下取数函数，按行渲染操作插槽。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: (config: object) => {
    port.config(config);
    return [
      { template: '<table/>' },
      {
        grid: { remove: vi.fn() },
        query: vi.fn(),
        reload: vi.fn(),
        setGridOptions: vi.fn(),
      },
    ];
  },
}));
vi.mock('#/views/app/personnel/shared', () => ({
  personnelGrid: (_: unknown, load: unknown) => ({ load }),
  PersonnelTag: { props: ['value'], template: '<i>{{value}}</i>' },
}));
// 清单外壳另有测试，这里只看传了什么。
vi.mock('#/views/app/workflow/tickets', async () => ({
  ...(await import('../workflow/tickets/progress')),
  ...(await import('../workflow/tickets/route-owner')),
  ...(await import('../workflow/tickets/rows')),
  ...(await import('../workflow/tickets/text')),
  RowActions: {
    props: ['actions', 'spread'],
    template: '<b>{{actions.map((x) => x.label).join()}}</b>',
  },
  TicketFrame: {
    props: ['title', 'message', 'rows', 'tabs', 'active'],
    template:
      '<main><h1>{{title}}</h1><p>{{message}}</p><slot name="actions"/><slot name="query"/><slot/><ul><slot v-for="row in rows" name="row" :row="row"/></ul></main>',
  },
  TicketQuery: {
    emits: ['search'],
    props: ['common'],
    template:
      '<button class="query" @click="$emit(\'search\', {keyword: \'甲\'})">{{common.join()}}</button>',
  },
  TicketState: { template: '<i/>' },
}));
vi.mock('#/components/os', () => ({
  dayText: (value: string) => value,
  OsRow: {
    template: '<li><slot/><slot name="meta"/><slot name="action"/></li>',
  },
}));
vi.mock('./editor.vue', () => ({
  default: {
    emits: ['close'],
    props: ['initial', 'row'],
    template:
      '<section class="editor"><button class="back" @click="$emit(\'close\')">返回</button></section>',
  },
}));
vi.mock('./action.vue', () => ({ default: { template: '<aside/>' } }));

const row = {
  actions: ['EDIT', 'DELETE', 'VIEW'],
  caseId: '1',
  content: '一店 店员 → 二店 店员',
  effectiveOn: '2027-01-08',
  employeeName: '合成甲',
  generation: '0',
  moveType: '调动',
  progress: '待提交',
  revisionNo: '1',
};
beforeEach(() => {
  vi.clearAllMocks();
  Object.assign(route, { fullPath: '/app/personnel/move', query: {} });
  port.caps.mockResolvedValue({ items: [{ action: 'transfer' }] });
  port.list.mockResolvedValue({
    counts: { 全部: '5', 已生效: '3', 待提交: '2' },
    items: [row],
    snapshot: 's',
    total: '5',
  });
});

// 挂载后由表格替身触发第一次读取。
function show() {
  const view = mount(MovePage, {
    global: {
      stubs: {
        AButton: { template: '<button><slot/></button>' },
      },
    },
  });
  const [{ gridOptions }] = port.config.mock.lastCall ?? [];
  const read = async () => {
    const reply = await gridOptions.load({ paging: { page: 1, pageSize: 20 } });
    await nextTick();
    return reply;
  };
  return { read, view };
}

// 顶栏「新建」打开的地址。
function openNew() {
  Object.assign(route, {
    fullPath: '/app/personnel/move?kind=new',
    query: { kind: 'new' },
  });
}

it('标题写还有几件没办完，筛选后写查到几件，读取失败不写件数', async () => {
  const { read, view } = show();
  expect(view.get('h1').text()).toBe('personnelMove.title');
  await read();
  expect(view.get('h1').text()).toBe('osMoves.moves.open:2');
  await view.get('.query').trigger('click');
  await read();
  expect(view.get('h1').text()).toBe('osMoves.moves.found:5');
  port.list.mockRejectedValueOnce({ code: 503 });
  await read();
  expect(view.get('h1').text()).toBe('personnelMove.title');
  expect(view.get('p').text()).toBe('读取失败');
});

it('手机清单写明谁、办什么、从哪天开始，按钮只来自获准动作', async () => {
  const { read, view } = show();
  await read();
  const text = view.get('li').text();
  for (const part of ['合成甲', '调动', row.content, '2027-01-08'])
    expect(text).toContain(part);
  expect(text).toContain('personnelMove.resume');
  expect(text).toContain('personnelMove.DELETE');
});

it('顶栏新建等读到发起资格才打开，关闭后去掉参数', async () => {
  openNew();
  const { read, view } = show();
  await nextTick();
  expect(view.find('.editor').exists()).toBe(false);
  await read();
  expect(view.find('.editor').exists()).toBe(true);
  await view.get('.back').trigger('click');
  expect(view.find('.editor').exists()).toBe(false);
  expect(port.replace).toHaveBeenCalledWith({ name: 'PersonnelMove' });
});

it('已停在清单时再点新建也能打开，关掉后还能再开', async () => {
  const { read, view } = show();
  await read();
  for (let time = 0; time < 2; time++) {
    openNew();
    await nextTick();
    expect(view.find('.editor').exists()).toBe(true);
    await view.get('.back').trigger('click');
    Object.assign(route, { fullPath: '/app/personnel/move', query: {} });
    await nextTick();
  }
  expect(view.find('.editor').exists()).toBe(false);
});

it('没有发起资格时停在清单，不报错，以后也不会突然弹出', async () => {
  port.caps.mockRejectedValueOnce({ code: 403 });
  openNew();
  const { read, view } = show();
  await read();
  expect(view.find('.editor').exists()).toBe(false);
  expect(view.get('p').text()).toBe('');
  expect(view.text()).not.toContain('personnelMove.start');
  await read();
  expect(view.find('.editor').exists()).toBe(false);
});

it('缓存里的旧页面收到新建地址时不打开', async () => {
  const Keyed = {
    components: { MovePage },
    template: '<MovePage key="/old"/>',
  };
  const view = mount(Keyed, {
    global: { stubs: { AButton: { template: '<button><slot/></button>' } } },
  });
  await port.config.mock.calls.at(-1)?.[0].gridOptions.load({ paging: {} });
  openNew();
  await nextTick();
  expect(view.find('.editor').exists()).toBe(false);
});

it('失权后立即收起办理和行', async () => {
  const { read, view } = show();
  await read();
  openNew();
  await nextTick();
  port.clear.mock.calls.at(-1)?.[0]();
  await nextTick();
  expect(view.find('.editor').exists()).toBe(false);
  expect(view.find('li').exists()).toBe(false);
  // 收回权限后写明原因，不能写成没有异动单。
  expect(view.find('main p').text()).toBe('personnel.denied');
  expect(view.element.parentElement?.childElementCount).toBe(1);
});
