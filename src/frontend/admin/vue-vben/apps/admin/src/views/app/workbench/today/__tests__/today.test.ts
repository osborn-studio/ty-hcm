// 今日页：各角色看到什么、哪块没读到、没有权限时怎样，都按真实请求封装验证。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { clearPersonnel } from '#/stores/personnel';

import Today from '../index.vue';
import { client, given, resetApi, rows } from './fixture';

const push = vi.hoisted(() => vi.fn());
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
    accessToken: 'synthetic',
    isAccessChecked: true,
    accessRoutes: [
      { path: '/app/relations', children: [{ path: '/app/personnel' }] },
    ],
  }),
}));
vi.mock('vue-router', () => ({
  useRouter: () => ({
    hasRoute: (name: string) => given.has(name),
    push,
  }),
}));

// 打开一次页面并等到全部读完。
async function open() {
  const view = mount(Today, {
    global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } },
  });
  await flushPromises();
  return view;
}
beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2027-01-02T04:00:00Z'), toFake: ['Date'] });
  resetApi();
});
afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
});

it('审批人：只有一件时进蓝块，不再重复列，标题写件数', async () => {
  given.add('PersonnelPending');
  client.desk.mockResolvedValue(rows.approval);
  const view = await open();
  expect(view.get('h1').text()).toBe('1 件事等你，没有逾期');
  expect(view.text()).toContain('1 月 2 日，周六。1 件要批准');
  expect(view.findAll('.os-slab')).toHaveLength(1);
  expect(view.get('.os-slab h2').text()).toBe('审批虚构乙的入职');
  expect(view.find('[data-testid="today-approve"]').exists()).toBe(false);
  await view.get('.os-slab button').trigger('click');
  expect(push).toHaveBeenCalledWith({
    name: 'PersonnelPending',
    query: { caseId: '18' },
  });
  view.unmount();
});

it('经办 HR：等我处理的排前面，等别人的单独列，写清等谁', async () => {
  given.add('PersonnelPending').add('PersonnelEntry');
  client.entry.mockResolvedValue(rows.entries);
  const view = await open();
  expect(view.get('h1').text()).toBe('2 件事等你，1 件逾期');
  expect(view.get('.os-slab h2').text()).toBe('核验虚构丙的入职资料');
  const todo = view.get('[data-testid="today-todo"]');
  expect(todo.findAll('li')).toHaveLength(1);
  expect(todo.text()).toContain('确认虚构丁到岗');
  const wait = view.get('[data-testid="today-wait"]');
  expect(wait.text()).toContain('虚构甲的入职');
  expect(wait.text()).toContain('等员工本人');
  // 每行只有一个按钮，读屏能听出是哪一件。
  expect(wait.findAll('li button')).toHaveLength(1);
  expect(wait.get('li button').attributes('aria-label')).toBe(
    '看进度：虚构甲的入职',
  );
  view.unmount();
});

it('没有下发的页面不发请求，也不出现那一块', async () => {
  given.add('PersonnelPending');
  const view = await open();
  for (const read of [client.entry, client.move, client.exit, client.daily])
    expect(read).not.toHaveBeenCalled();
  expect(view.text()).not.toContain('人员');
  view.unmount();
});

it('没有事的人看到清楚的说法，没有蓝块也没有假按钮', async () => {
  given.add('PersonnelPending');
  const view = await open();
  expect(view.get('h1').text()).toBe('现在没有事等你');
  expect(view.find('.os-slab').exists()).toBe(false);
  // 标题说过的话，下面不再重复。
  expect(view.text().split('现在没有事等你')).toHaveLength(2);
  expect(view.text()).toContain('要批准或处理的单据会出现在这里');
  expect(view.find('button').exists()).toBe(false);
  view.unmount();
});

it('读取中不写件数', async () => {
  given.add('PersonnelPending');
  client.desk.mockReturnValue(new Promise(() => {}));
  const view = await open();
  expect(view.get('h1').text()).toBe('正在读取今天的事');
  expect(view.text()).not.toMatch(/\d 件/);
  view.unmount();
});

it('一块没读到不影响别的块，能单独重读，件数写明不全', async () => {
  given.add('PersonnelPending').add('PersonnelEntry');
  client.desk.mockResolvedValue(rows.approval);
  client.entry.mockRejectedValueOnce(new Error('offline'));
  const view = await open();
  expect(view.get('h1').text()).toBe('读到 1 件事等你');
  expect(view.get('[role=alert]').text()).toContain('入职单没有读到');
  client.entry.mockResolvedValue(rows.entries);
  await view.get('[data-testid="today-retry-entry"]').trigger('click');
  await flushPromises();
  expect(client.desk).toHaveBeenCalledTimes(1);
  expect(view.find('[role=alert]').exists()).toBe(false);
  expect(view.get('h1').text()).toBe('3 件事等你，1 件逾期');
  view.unmount();
});

it('全部没读到时不说没有事', async () => {
  given.add('PersonnelPending');
  client.desk.mockRejectedValue(new Error('offline'));
  const view = await open();
  expect(view.get('h1').text()).toBe('没有读到今天的事');
  expect(view.text()).not.toContain('现在没有事等你');
  expect(view.text()).not.toContain('件数');
  view.unmount();
});

it('全部没读到时只提醒一次，点一下全部重读', async () => {
  given.add('PersonnelPending').add('PersonnelEntry').add('PersonnelExit');
  for (const read of [client.desk, client.entry, client.exit])
    read.mockRejectedValueOnce(new Error('offline'));
  const view = await open();
  expect(view.findAll('[role=alert]')).toHaveLength(1);
  client.desk.mockResolvedValue(rows.approval);
  await view.get('[role=alert] button').trigger('click');
  await flushPromises();
  for (const read of [client.desk, client.entry, client.exit])
    expect(read).toHaveBeenCalledTimes(2);
  expect(view.get('h1').text()).toBe('1 件事等你，没有逾期');
  view.unmount();
});

it('一块失权会清掉全部人事内容，其余的自动重读一次', async () => {
  given.add('PersonnelPending').add('PersonnelEntry');
  client.desk.mockResolvedValue(rows.approval);
  client.entry.mockRejectedValue({ code: 403 });
  const view = await open();
  await flushPromises();
  expect(view.get('h1').text()).toBe('1 件事等你，没有逾期');
  expect(view.find('[role=alert]').exists()).toBe(false);
  expect(client.entry).toHaveBeenCalledTimes(1);
  expect(client.desk).toHaveBeenCalledTimes(2);
  view.unmount();
});

it('能看的几块全被收回时写没有权限，不说没有事', async () => {
  given.add('PersonnelPending').add('PersonnelEntry');
  client.desk.mockRejectedValue({ code: 403 });
  client.entry.mockRejectedValue({ code: 403 });
  const view = await open();
  await flushPromises();
  expect(view.get('h1').text()).toBe('没有权限查看今天的事');
  expect(view.text()).toContain('没有权限查看');
  expect(view.text()).not.toContain('现在没有事等你');
  expect(view.find('[role=alert]').exists()).toBe(false);
  view.unmount();
});

it('别处发现失权时立即撤下旧内容', async () => {
  given.add('PersonnelPending');
  client.desk.mockResolvedValueOnce(rows.approval);
  const view = await open();
  client.desk.mockReturnValue(new Promise(() => {}));
  clearPersonnel();
  await flushPromises();
  expect(view.text()).not.toContain('虚构乙');
  view.unmount();
});

it('有花名册的人看到在职和待入职人数，读不到时不写 0', async () => {
  given.add('PersonnelPending').add('PersonnelRoster');
  client.daily.mockImplementation(({ tab }: { tab: string }) =>
    Promise.resolve({ total: tab === 'ACTIVE' ? 5 : 1 }),
  );
  const view = await open();
  const people = view.get('[data-testid="today-people"]');
  expect(people.text()).toContain('5 人');
  expect(people.text()).toContain('1 人');
  view.unmount();
  client.daily.mockRejectedValue(new Error('offline'));
  const again = await open();
  const failed = again.get('[data-testid="today-people"]').text();
  expect(failed).toContain('没有读取成功');
  expect(failed).not.toContain('0 人');
  again.unmount();
});

// 名册数不出没有权限看的待入职，零分不清是没有还是看不到，不能写成 0 人。
it('名册里数不到的人数不写 0', async () => {
  given.add('PersonnelPending').add('PersonnelRoster');
  client.daily.mockImplementation(({ tab }: { tab: string }) =>
    Promise.resolve(tab === 'ACTIVE' ? { total: 7 } : {}),
  );
  const view = await open();
  const people = view.get('[data-testid="today-people"]').text();
  expect(people).toContain('7 人');
  expect(people).not.toContain('待入职');
  expect(people).not.toContain('0 人');
  view.unmount();
});

it('事多时先列八件，其余点开再看', async () => {
  given.add('PersonnelPending');
  client.desk.mockResolvedValue({
    ...rows.approval,
    items: Array.from({ length: 12 }, (_, i) => ({
      ...rows.approval.items[0],
      caseId: `${i + 50}`,
    })),
    total: '12',
  });
  const view = await open();
  const approve = view.get('[data-testid="today-approve"]');
  expect(approve.findAll('li')).toHaveLength(8);
  const more = approve.get('[data-testid="today-more"]');
  expect(more.text()).toBe('再看 3 件');
  await more.trigger('click');
  expect(approve.findAll('li')).toHaveLength(11);
  view.unmount();
});
