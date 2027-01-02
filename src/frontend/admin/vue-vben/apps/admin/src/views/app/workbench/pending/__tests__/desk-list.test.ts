// 审批清单：件数标题、顶栏带来的姓名、每行一个动作。网络和表格用合成替身。
import { defineComponent, h, KeepAlive, nextTick, reactive } from 'vue';

import { enableAutoUnmount, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { ask, takeAsked } from '#/layouts/shell/asked';

import DeskList from '../../../personnel/approval/desk-list.vue';

const port = vi.hoisted(() => ({
  desk: vi.fn(),
  form: {
    resetForm: vi.fn(async () => undefined),
    setValues: vi.fn(async () => undefined),
  },
  grid: vi.fn(),
  leave: [] as ((to: object) => void)[],
  open: vi.fn(),
  phone: { value: false },
  push: vi.fn(),
  revoke: vi.fn(),
}));
const here = '/app/workbench/pending'; // 顶栏查找带去的地址
const route = reactive<{ name: string; query: Record<string, string> }>({
  name: 'PersonnelPending',
  query: {},
});
vi.mock('vue-router', () => ({
  onBeforeRouteUpdate: (run: (to: object) => void) => port.leave.push(run),
  useRoute: () => route,
  useRouter: () => ({ push: port.push }),
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
vi.mock('#/views/app/workflow/tickets/phone', async () => {
  const { ref } = await import('vue');
  return { usePhone: () => ref(port.phone.value) };
});
vi.mock('#/api', () => ({
  personnelLabel: (_group: string, value: string) => value,
  personnelMessage: () => '读取失败',
  personnelPaging: (paging: object) => paging,
  personnelTone: () => 'default',
  usePersonnel: (clear: () => void) => {
    port.revoke.mockImplementation(clear);
    return { approval: { PersonnelApprovalDesk: port.desk } };
  },
}));
type Loader = (query: object) => Promise<{ items: object[]; total: number }>;
// 表格替身：记下取数函数，把当前行交给单元格插槽。
vi.mock('#/adapter/vxe-table', async () => {
  const { defineComponent, h, shallowRef } = await import('vue');
  return {
    useVbenVxeGrid: (config: { gridOptions: { load: Loader } }) => {
      const rows = shallowRef<object[]>([]);
      const load = async () => {
        const paging = { page: 1, pageSize: 20 };
        const reply = await config.gridOptions.load({ paging });
        rows.value = reply.items;
      };
      port.grid(config);
      const Grid = defineComponent({
        mounted: load,
        setup:
          (_, { slots }) =>
          () =>
            h('table', [
              rows.value.map((row) =>
                h('tr', [
                  slots.employeeName?.({ row }),
                  slots.title?.({ row }),
                  h('td', { class: 'do' }, slots.actions?.({ row })),
                ]),
              ),
              rows.value.length === 0 && slots.empty?.(),
            ]),
      });
      const grid = { reloadData: vi.fn(async () => (rows.value = [])) };
      return [
        Grid,
        { grid, query: load, reload: load, setGridOptions: vi.fn() },
      ];
    },
  };
});
vi.mock('#/views/app/personnel/shared', () => ({
  personnelGrid: (_columns: unknown, load: Loader) => ({ load }),
  PersonnelTag: { props: ['value'], template: '<i>{{value}}</i>' },
}));
vi.mock('../../../personnel/shared', () => ({
  personnelGrid: (_columns: unknown, load: Loader) => ({ load }),
  PersonnelTag: { props: ['value'], template: '<i>{{value}}</i>' },
}));
vi.mock('../../../workflow/tickets/ticket-query.vue', () => ({
  default: {
    emits: ['search'],
    methods: { reset: () => undefined },
    props: ['common', 'schema', 'used'],
    setup(_: unknown, { expose }: { expose: (value: object) => void }) {
      expose({ api: port.form });
      return {};
    },
    template:
      '<section><button class="find" @click="$emit(\'search\',{keyword:\'乙\'})">找</button><button class="wipe" @click="$emit(\'search\',{})">清</button>{{common.join()}}</section>',
  },
}));
vi.mock('../../../personnel/approval/desk-drawer.vue', () => ({
  default: {
    methods: { close: () => undefined, open: port.open },
    template: '<aside/>',
  },
}));
// 留着不卸载的页面会抢走下一条带来的姓名。
enableAutoUnmount(afterEach);
beforeEach(() => {
  vi.clearAllMocks();
  port.leave.length = 0;
  port.phone.value = false;
  route.query = {};
  port.desk.mockResolvedValue({ items: [], total: '0' });
});

// 挂载后等首次读取完成。
async function show(tab = 'pending', rows: object[] = []) {
  port.desk.mockResolvedValue({ items: rows, total: String(rows.length) });
  const view = mount(DeskList, {
    global: { stubs: { ATag: true, 'a-tag': { template: '<i><slot/></i>' } } },
    props: { tab: tab as 'pending' },
  });
  // 标题不再只是页面名字，说明第一次读取已经显示出来。
  await vi.waitFor(() =>
    expect(view.get('h1').text()).toContain('osMoves.desk.'),
  );
  return view;
}
const entry = {
  caseId: '1',
  employeeName: '合成甲',
  kind: 'ENTRY',
  title: '员工入职',
};

it('页头写还有几件要办，没有时也说清楚', async () => {
  const view = await show('pending', [entry, { ...entry, caseId: '2' }]);
  expect(view.get('h1').text()).toBe('osMoves.desk.pending:2');
  const none = await show('pending');
  expect(none.get('h1').text()).toBe('osMoves.desk.pendingNone');
});

it('没读到时标题只写页面名字，不写 0 件', async () => {
  port.desk.mockRejectedValue(new Error('断开'));
  const view = mount(DeskList, { props: { tab: 'mine' } });
  await vi.waitFor(() => expect(view.text()).toContain('读取失败'));
  expect(view.get('h1').text()).toBe('personnelDesk.mine');
});

it('筛过以后标题写查到几件，不说成全部', async () => {
  const view = await show('pending', [entry]);
  await view.get('.find').trigger('click');
  await vi.waitFor(() =>
    expect(view.get('h1').text()).toBe('osMoves.desk.found:1'),
  );
  expect(port.desk).toHaveBeenLastCalledWith(
    expect.objectContaining({ keyword: '乙' }),
  );
});

// 顶栏查找带来的文字先填进表单，第一次读取就带上。
it('顶栏带来姓名时作为初始条件立即查询', async () => {
  ask(here, '合成甲');
  await show('pending', [entry]);
  expect(port.desk).toHaveBeenCalledTimes(1);
  expect(port.desk).toHaveBeenCalledWith(
    expect.objectContaining({ keyword: '合成甲' }),
  );
  await vi.waitFor(() =>
    expect(port.form.setValues).toHaveBeenCalledWith({ keyword: '合成甲' }),
  );
});

it('没有带姓名时不带条件，也不动表单', async () => {
  await show('pending');
  expect(port.desk.mock.calls[0]?.[0].keyword).toBeUndefined();
  expect(port.form.setValues).not.toHaveBeenCalled();
});

it('停在本页时又查了一次就重新查，清空后以页面为准', async () => {
  ask(here, '合成甲');
  const view = await show('pending', [entry]);
  await view.get('.wipe').trigger('click');
  await vi.waitFor(() => expect(port.desk).toHaveBeenCalledTimes(2));
  expect(port.desk.mock.calls[1]?.[0].keyword).toBeUndefined();
  // 打开别的单据只换定位，不把清空的姓名带回来。
  port.leave[0]?.({ name: route.name, query: { caseId: '1' } });
  await vi.waitFor(() => expect(port.desk).toHaveBeenCalledTimes(3));
  expect(port.desk.mock.calls[2]?.[0].keyword).toBeUndefined();
  ask(here, '合成甲');
  await vi.waitFor(() => expect(port.desk).toHaveBeenCalledTimes(4));
  expect(port.desk.mock.calls[3]?.[0].keyword).toBe('合成甲');
});

it('别的清单不取走带给待办的姓名', async () => {
  ask(here, '合成甲');
  await show('handled');
  expect(port.desk.mock.calls[0]?.[0].keyword).toBeUndefined();
  expect(takeAsked(here)).toBe('合成甲');
});

// 收起的条件不能把常用的藏掉。
it('已办理常按日期找，日期一直露出', async () => {
  const handled = await show('handled');
  expect(handled.get('section').text()).toContain('keyword,matter,dates');
  const pending = await show('pending');
  expect(pending.get('section').text()).toMatch(/keyword,matter$/);
});

it('待办每行只有处理一个按钮', async () => {
  const view = await show('pending', [
    { ...entry, actions: ['APPROVE', 'RETURN'] },
  ]);
  const buttons = view.get('.do').findAll('button');
  expect(buttons.map((x) => x.text())).toEqual(['personnelDesk.process']);
  await buttons[0]?.trigger('click');
  expect(port.open).toHaveBeenCalledWith(expect.objectContaining(entry));
});

it('我发起的右边放能办的那件事，点姓名看详情', async () => {
  const view = await show('mine', [
    { ...entry, actions: ['REVISE'] },
    { ...entry, actions: ['WITHDRAW'], caseId: '2' },
    { ...entry, caseId: '3' },
  ]);
  const cells = view.findAll('.do');
  expect(cells.map((x) => x.text())).toEqual([
    'personnelDesk.REVISE',
    'personnelDesk.WITHDRAW',
    'personnelDesk.view',
  ]);
  await cells[0]?.get('button').trigger('click');
  expect(port.push).toHaveBeenCalledWith({
    name: 'PersonnelEntry',
    query: { action: 'REVISE', caseId: '1' },
  });
  await view.findAll('.ticket-open')[0]?.trigger('click');
  expect(port.open).toHaveBeenCalledWith(
    expect.objectContaining({ caseId: '1' }),
  );
});

it('同一张单能办几件事时其余收进更多，不丢入口', async () => {
  const view = await show('mine', [
    { ...entry, actions: ['PROXY', 'VERIFY', 'WITHDRAW'] },
  ]);
  expect(view.get('.do').findAll('button')).toHaveLength(2);
});

it('手机上排成清单，不再重复画表格里的按钮', async () => {
  port.phone.value = true;
  const view = await show('pending', [
    { ...entry, content: '一店 合成店员', requiredAction: '同意或退回' },
  ]);
  const row = view.get('li');
  expect(row.text()).toContain('合成甲');
  expect(row.text()).toContain('一店 合成店员');
  expect(row.text()).toContain('同意或退回');
  expect(row.findAll('button')).toHaveLength(1);
});

it('权限被收回时清空清单并说明没有权限', async () => {
  const view = await show('pending', [entry]);
  port.revoke();
  await nextTick();
  await nextTick();
  expect(view.text()).not.toContain('合成甲');
  expect(view.text()).toContain('os.state.deniedHint');
  expect(view.get('h1').text()).toBe('personnelDesk.pending');
});

it('切走再回来按原条件重读，不重复套用顶栏带来的姓名', async () => {
  ask(here, '合成甲');
  const state = reactive({ on: true });
  const view = mount(
    defineComponent({
      setup: () => () =>
        h(KeepAlive, () => (state.on ? h(DeskList, { tab: 'pending' }) : null)),
    }),
  );
  await vi.waitFor(() => expect(port.desk).toHaveBeenCalledTimes(1));
  await view.get('.wipe').trigger('click');
  await vi.waitFor(() => expect(port.desk).toHaveBeenCalledTimes(2));
  state.on = false;
  await nextTick();
  state.on = true;
  await vi.waitFor(() => expect(port.desk).toHaveBeenCalledTimes(3));
  expect(port.desk.mock.calls[2]?.[0].keyword).toBeUndefined();
});

// 后台把改入职日期写成「入职改期」，清单要和筛选项同一个叫法。
it('事项按登记过的名称写，没登记的才用后台文字', async () => {
  const rows = [
    { actions: [], caseId: '1', employeeName: '甲', title: '入职改期' },
    { actions: [], caseId: '2', employeeName: '乙', title: '没登记的事' },
  ];
  const view = await show('pending', rows);
  expect(view.text()).toContain('ENTRY_DATE');
  expect(view.text()).not.toContain('入职改期');
  expect(view.text()).toContain('没登记的事');
});
