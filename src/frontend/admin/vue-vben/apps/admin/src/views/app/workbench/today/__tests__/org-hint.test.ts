// 今日页提示有几件组织变更：只有组织待办这一页的人才读，读不到就当没有这回事。
import type { VueWrapper } from '@vue/test-utils';

import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { clearPersonnel } from '#/stores/personnel';

import Today from '../index.vue';
import { client, given, resetApi, rows } from './fixture';

const desk = vi.hoisted(() => vi.fn()); // 组织待办的清单接口
const session = vi.hoisted(() => ({ epoch: 1 })); // 登录和选账的代次
vi.mock('#/api/composables/enterprise-workflow', () => ({
  workflow: { WorkflowDesk: desk },
}));
vi.mock('#/stores/book-epoch', () => ({
  bookEpoch: {
    capture: () => session.epoch,
    current: (value: number) => value === session.epoch,
  },
}));
vi.mock('@vben/locales', async () => {
  const { locales } = await import('./fixture');
  return locales;
});
vi.mock('#/api', async (source) => {
  const { groups } = await import('./fixture');
  const { onPersonnelClear } = await import('#/stores/personnel');
  return {
    ...(await source<object>()),
    fetchPersonnel: () => groups,
    usePersonnel: (clear: () => void) => {
      onPersonnelClear(clear);
      return groups;
    },
  };
});
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessRoutes: [],
    accessToken: 'synthetic',
    isAccessChecked: true,
  }),
}));
vi.mock('vue-router', () => ({
  useRouter: () => ({
    hasRoute: (name: string) => given.has(name),
    push: vi.fn(),
  }),
}));

/** 今日页上的那一行，没有时找不到。 */
const line = (view: VueWrapper) => view.find('[data-testid="today-org"]');
/** 打开一次页面并等到全部读完。 */
async function open() {
  const view = mount(Today, {
    global: { stubs: { RouterLink: RouterLinkStub } },
  });
  await flushPromises();
  return view;
}
beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2027-01-02T04:00:00Z'), toFake: ['Date'] });
  resetApi();
  session.epoch = 1;
  given.add('PersonnelPending').add('OrganizationDesk');
  desk.mockReset().mockResolvedValue({ bookId: '8', pending: '2' });
});
afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
});

it('有等我处理的组织变更时给一行数量，点了进组织待办', async () => {
  client.desk.mockResolvedValue(rows.approval);
  const view = await open();
  expect(line(view).text()).toBe('有 2 件组织变更等你处理，去组织待办');
  const link = view
    .findAllComponents(RouterLinkStub)
    .find((row) => row.attributes('data-testid') === 'today-org');
  expect(link?.props('to')).toEqual({ name: 'OrganizationDesk' });
  // 两种待办分开写，标题的件数不加进去。
  expect(view.get('h1').text()).toBe('1 件事等你，没有逾期');
  // 只要数量，不带回多余的单据。
  expect(desk).toHaveBeenCalledTimes(1);
  expect(desk.mock.calls[0]?.[0]).toMatchObject({
    page: 1,
    pageSize: 1,
    tab: 'pending',
  });
  view.unmount();
});

it('只有组织变更等我时，不说成没有事等你', async () => {
  const view = await open();
  expect(view.get('h1').text()).toBe('没有人事的事等你');
  expect(view.text()).not.toContain('现在没有事等你');
  expect(line(view).exists()).toBe(true);
  view.unmount();
});

it.each([
  ['零件', { bookId: '8', pending: '0' }],
  ['省略数量', { bookId: '8' }],
  ['数量不合规', { bookId: '8', pending: '-1' }],
])('%s时不显示，标题照旧', async (_name, reply) => {
  desk.mockResolvedValue(reply);
  const view = await open();
  expect(line(view).exists()).toBe(false);
  expect(view.get('h1').text()).toBe('现在没有事等你');
  view.unmount();
});

it('读不到数量时不显示也不报错，其他内容照常', async () => {
  for (const code of [403, 500, undefined]) {
    desk.mockRejectedValue({ code });
    client.desk.mockResolvedValue(rows.approval);
    const view = await open();
    expect(line(view).exists()).toBe(false);
    expect(view.find('[role=alert]').exists()).toBe(false);
    expect(view.get('.os-slab h2').text()).toBe('审批虚构乙的入职');
    view.unmount();
  }
});

it('数量还没回来时，人事的事先显示出来', async () => {
  desk.mockReturnValue(new Promise(() => {}));
  client.desk.mockResolvedValue(rows.approval);
  const view = await open();
  expect(view.get('h1').text()).toBe('1 件事等你，没有逾期');
  expect(line(view).exists()).toBe(false);
  view.unmount();
});

it('没有组织待办这一页的人不发请求', async () => {
  given.delete('OrganizationDesk');
  const view = await open();
  expect(desk).not.toHaveBeenCalled();
  expect(line(view).exists()).toBe(false);
  view.unmount();
});

it('权限被收回时先撤下数量，再按新的权限重读', async () => {
  const view = await open();
  expect(line(view).exists()).toBe(true);
  desk.mockRejectedValue({ code: 403 });
  clearPersonnel();
  await flushPromises();
  expect(desk).toHaveBeenCalledTimes(2);
  expect(line(view).exists()).toBe(false);
  view.unmount();
});

it('换账套后才回来的数量不显示', async () => {
  let reply!: (value: unknown) => void;
  desk.mockReturnValue(
    new Promise((resolve) => {
      reply = resolve;
    }),
  );
  const view = await open();
  session.epoch = 2;
  reply({ bookId: '8', pending: '2' });
  await flushPromises();
  expect(line(view).exists()).toBe(false);
  view.unmount();
});
