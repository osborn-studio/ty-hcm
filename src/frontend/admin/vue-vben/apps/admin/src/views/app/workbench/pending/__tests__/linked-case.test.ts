// 待办网址带单据编号时，在本人的待办里找到才打开，找不到都是同一句话。
import type { DeskResponse } from '../../../personnel/approval/desk';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { holdCase, takeCase } from '#/stores/linked-case';

import { deskPage } from '../../../personnel/approval/desk';
import DeskList from '../../../personnel/approval/desk-list.vue';
import { findPending, linkedDesk } from '../blocked/list';

// 接口和表格用替身，查找、裁剪和页面逻辑是真的。
const api = vi.hoisted(() => ({ PersonnelApprovalDesk: vi.fn() }));
const drawer = vi.hoisted(() => ({ close: vi.fn(), open: vi.fn() }));
const nav = vi.hoisted(() => ({
  load: (_: object): unknown => undefined,
  push: vi.fn(),
  update: (_: object) => {},
}));
const words = vi.hoisted(() => '这张单据不在你当前账套的待办里');
// 只换掉接口、表格和地址，列表逻辑用真的。
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => ({
  personnelLabel: (_group: string, value: string) => value,
  personnelMessage: () => 'failed',
  personnelPaging: () => ({ page: 1, pageSize: 20 }),
  personnelTone: () => 'default',
  usePersonnel: () => ({ approval: api }),
}));
vi.mock('vue-router', () => ({
  onBeforeRouteUpdate: (next: (to: object) => void) => {
    nav.update = next;
  },
  useRoute: () => ({ name: 'Pending', query: {} }),
  useRouter: () => nav,
}));
// 表格挂载后马上读取一次，和真实表格相同。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: ({ gridOptions }: { gridOptions: typeof nav }) => {
    nav.load = gridOptions.load;
    const reload = () => gridOptions.load({});
    return [
      { mounted: reload, template: '<i />' },
      { grid: {}, reload, setGridOptions: () => {} },
    ];
  },
}));
// 页面外框用真的，筛选和标签只留占位。
vi.mock('../../../personnel/shared', () => ({
  PersonnelTag: { template: '<i />' },
  personnelGrid: (_: unknown, load: unknown) => ({ load }),
}));
vi.mock('../../../workflow/tickets/ticket-query.vue', () => ({
  default: { template: '<i />' },
}));
// 抽屉只记下打开了哪一张。
vi.mock('../../../personnel/approval/desk-drawer.vue', () => ({
  default: { methods: drawer, template: '<i />' },
}));
vi.mock('../blocked/labels', () => ({ blockedText: (key: string) => key }));
vi.mock('../../../personnel/approval/labels', () => ({
  t: (key: string) => (key === 'notPending' ? words : key),
}));

/** 造出连续编号的待办。 */
const rows = (from: number, count: number) =>
  Array.from({ length: count }, (_, index) => ({ caseId: `${from + index}` }));
/** 按页返回一份待办，超过总数时为空。 */
function paged(all: { caseId: string }[]) {
  return async (query: {
    page?: number;
    pageSize?: number;
    snapshot?: string;
  }): Promise<DeskResponse> => {
    const { page = 1, pageSize = 20 } = query;
    // 每页都带同一个快照，翻页时要原样送回。
    return {
      items: all.slice((page - 1) * pageSize, page * pageSize),
      snapshot: 's-1',
      total: String(all.length) as never,
    };
  };
}

// 每条用例开始前，手里都没有编号。
beforeEach(() => {
  vi.resetAllMocks();
  takeCase();
});

/** 打开我的待办。 */
async function show(tab: 'handled' | 'pending' = 'pending') {
  const view = mount(DeskList, { props: { tab } });
  await flushPromises();
  return view;
}

// 0007 和 7 不是同一张。
it('在本人的待办里逐页查找，编号要完全相同', async () => {
  const read = vi.fn(paged([...rows(1, 150), { caseId: '0007' }]));
  const at = (paging: { page: number }, snapshot?: string) =>
    read({ ...paging, ...(snapshot && { snapshot }) });
  await expect(findPending('0007', at)).resolves.toEqual({ caseId: '0007' });
  // 第二页沿用第一页的快照，服务器才接受。
  expect(read.mock.calls.map(([query]) => query)).toEqual([
    { page: 1, pageSize: 100 },
    { page: 2, pageSize: 100, snapshot: 's-1' },
  ]);
  await expect(findPending('999', at)).resolves.toBeUndefined();
});

it('没有待办时只查一页就停', async () => {
  const at = vi.fn(async () => ({ items: [], total: '0' as never }));
  await expect(findPending('7', at)).resolves.toBeUndefined();
  expect(at).toHaveBeenCalledOnce();
});

it('列表返回总数不准时也会停下', async () => {
  // 说有 1000 条，第二页却没有内容。
  const at = vi.fn(async ({ page }: { page: number }) => ({
    items: page === 1 ? rows(1, 100) : [],
    total: '1000' as never,
  }));
  await expect(findPending('x', at)).resolves.toBeUndefined();
  expect(at).toHaveBeenCalledTimes(2);
});

// 接收确认只能看四项，带编号打开也一样。
it('带编号打开的单据和列表里的一样裁剪', async () => {
  const row = {
    caseId: '7',
    content: '内部说明',
    requiredAction: '确认接收',
    submitter: '模拟经办人',
  };
  // 接口同时给出列表和指定的那一张。
  const accept = vi.fn();
  const load = async () => ({ items: [row], selected: row });
  await deskPage().read(load, accept);
  const [{ items, selected }] = accept.mock.calls[0] ?? [];
  expect(selected).toEqual(items[0]);
  expect(JSON.stringify(selected)).not.toContain('内部说明');
});

// 只打开，办理由本人点。
it('单据在当前页时直接打开，不多查，也不办理', async () => {
  api.PersonnelApprovalDesk.mockImplementation(paged(rows(1, 3)));
  holdCase('2');
  const view = await show();
  expect(drawer.open.mock.calls).toEqual([[{ caseId: '2' }]]);
  expect(api.PersonnelApprovalDesk).toHaveBeenCalledOnce();
  expect(view.text()).not.toContain(words);
  // 刷新列表不再弹出。
  await nav.load({});
  expect(drawer.open).toHaveBeenCalledOnce();
});

it('单据在后面几页时也能打开', async () => {
  api.PersonnelApprovalDesk.mockImplementation(paged(rows(1, 130)));
  holdCase('125');
  await show();
  expect(drawer.open.mock.calls).toEqual([[{ caseId: '125' }]]);
});

// 不存在、不是本人的、已经办完，服务器的待办里都没有。
it('不在待办里时只打开列表并说明，再查时说明消失', async () => {
  api.PersonnelApprovalDesk.mockImplementation(paged(rows(1, 3)));
  holdCase('999');
  const view = await show();
  expect(drawer.open).not.toHaveBeenCalled();
  expect(view.text()).toContain(words);
  // 只查过「我的待办」，没有用别的页签去试。
  for (const [query] of api.PersonnelApprovalDesk.mock.calls)
    expect(query.tab).toBe('pending');
  await nav.load({});
  await flushPromises();
  expect(view.text()).not.toContain(words);
});

// 平时打开待办，不多查一次。
it('没有带编号时照旧只打开列表', async () => {
  api.PersonnelApprovalDesk.mockImplementation(paged(rows(1, 30)));
  const view = await show();
  expect(api.PersonnelApprovalDesk).toHaveBeenCalledOnce();
  expect(drawer.open).not.toHaveBeenCalled();
  expect(view.text()).not.toContain(words);
});

// 断网以后点重试，还要能打开。
it('读取失败时编号不丢，重试后打开', async () => {
  api.PersonnelApprovalDesk.mockRejectedValueOnce({ code: 503 });
  api.PersonnelApprovalDesk.mockImplementation(paged(rows(1, 3)));
  holdCase('3');
  await show();
  expect(drawer.open).not.toHaveBeenCalled();
  await nav.load({});
  expect(drawer.open.mock.calls).toEqual([[{ caseId: '3' }]]);
});

// 只换编号时，页面不会重新加载。
it('页面开着时又打开一个待办网址，换成新的单据', async () => {
  api.PersonnelApprovalDesk.mockImplementation(paged(rows(1, 3)));
  await show();
  holdCase('1');
  nav.update({ name: 'Pending', query: {} });
  await flushPromises();
  expect(drawer.open.mock.calls).toEqual([[{ caseId: '1' }]]);
});

// 编号只用于我的待办。
it('在已办理里不取编号', async () => {
  api.PersonnelApprovalDesk.mockImplementation(paged(rows(1, 3)));
  holdCase('1');
  await show('handled');
  expect(drawer.open).not.toHaveBeenCalled();
});

// 卡住的单据没有处置资格时，原来就不说明，保持不变。
it('卡住的单据链接不受影响', async () => {
  const read = async () => ({ items: [{ caseId: '8' }] });
  const link = { caseId: '8', tab: 'blocked' };
  const data = await linkedDesk('pending', link, read);
  expect(data.selected).toBeUndefined();
  expect(data).not.toHaveProperty('missing', true);
});
