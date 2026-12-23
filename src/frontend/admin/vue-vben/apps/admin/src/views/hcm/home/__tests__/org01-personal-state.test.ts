// 本人范围明确区分成功空集、资格变化和读取故障。
import { flushPromises, mount } from '@vue/test-utils';
import { Alert, Button, Empty } from 'ant-design-vue';
import { afterEach, expect, it, vi } from 'vitest';

import PersonalScopes from '../personal-scopes.vue';

const mine = vi.hoisted(() => vi.fn());
vi.mock('#/api', () => ({
  useHcmAllocations: () => ({ mine: { mutateAsync: mine } }),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 使用真实范围组件挂载。
function page() {
  return mount(PersonalScopes, {
    global: { components: { AAlert: Alert, AButton: Button, AEmpty: Empty } },
  });
}

afterEach(() => {
  vi.restoreAllMocks();
});

it('读取故障不渲染计数并显示可重试原因', async () => {
  mine.mockRejectedValue(new Error('synthetic-offline'));
  const view = page();
  await flushPromises();

  expect(view.find('[data-personal="count"]').exists()).toBe(false);
  expect(view.text()).toContain('hcm.personal.failed');
  expect(view.text()).not.toContain('hcm.personal.empty');
  view.unmount();
});

it('范围 403 通知父层资格变化且不显示零条', async () => {
  mine.mockRejectedValue({ code: 403 });
  const view = page();
  await flushPromises();

  expect(view.emitted('lost')).toEqual([['changed']]);
  expect(view.find('[data-personal="count"]').exists()).toBe(false);
  expect(view.text()).not.toContain('hcm.personal.empty');
  view.unmount();
});

it('普通范围页显示业务名和账套截止，不直出内部键或原始时刻', async () => {
  mine.mockResolvedValue({
    context: {
      bookId: '1',
      timeZone: 'Asia/Shanghai',
      evaluatedAt: '2026-12-30T00:00:00Z',
    },
    items: [
      {
        roleId: '9007199254740993',
        roleName: '店长',
        itemId: 'view',
        itemName: '排班查看',
        objectId: 'store-1',
        objectName: '滨江2店',
        kind: 'STORE',
        key: 'STORE-001',
        until: '2026-12-31T10:00:00Z',
        dateFrom: '2026-12-30',
        dateTo: '2026-12-31',
      },
    ],
    total: '1',
  });
  const view = page();
  await flushPromises();

  expect(view.text()).toContain('店长');
  expect(view.text()).toContain('滨江2店');
  expect(view.text()).toContain('2026-12-31 18:00:00');
  expect(view.text()).not.toContain('9007199254740993');
  expect(view.text()).not.toContain('STORE');
  expect(view.text()).not.toContain('2026-12-31T10:00:00Z');
  view.unmount();
});

it('正总数与空集合矛盾时按不可核响应处理', async () => {
  mine.mockResolvedValue({ items: [], total: '2' });
  const view = page();
  await flushPromises();

  expect(view.find('[data-personal="count"]').exists()).toBe(false);
  expect(view.text()).toContain('hcm.personal.failed');
  view.unmount();
});

it('合法成功空集显示实际零条和无告警', async () => {
  mine.mockResolvedValue({ items: [], total: '0' });
  const view = page();
  await flushPromises();

  expect(view.get('[data-personal="count"]').text()).toContain('0');
  expect(view.text()).toContain('hcm.personal.empty');
  expect(view.find('[role="alert"]').exists()).toBe(false);
  view.unmount();
});

// 协议错误不能展示成功空集。
it.each([
  { total: '-1' },
  { total: 'x' },
  { total: 0 },
  { items: {} },
  { items: null },
  { items: [{}] },
])('格式异常不展示计数 %#', async (data) => {
  mine.mockResolvedValue(data);
  const view = page();
  await flushPromises();
  expect(view.find('[data-personal=count]').exists()).toBe(false);
  expect(view.text()).toContain('hcm.personal.failed');
  view.unmount();
});

// 验证多条的真实展开和实际组件状态中的原始标识。
it('首行保留原始精度，后续行需主动展开', async () => {
  const context = {
    bookId: '1',
    timeZone: 'Asia/Shanghai',
    evaluatedAt: '2026-12-18T00:00:00Z',
  };
  const row = {
    roleId: '9007199254740993',
    kind: 'STORE',
    key: 'STORE-001',
    itemId: 'payroll-read',
    objectId: 'store-001',
    until: '2027-01-01T00:00:00+08:00',
  };
  mine.mockResolvedValue({
    context,
    items: [row, { ...row, objectId: 'store-002' }],
    total: '2',
  });
  const view = page();
  await flushPromises();
  const state = view.vm;
  expect(state.snapshot[0]).toMatchObject(row);
  expect(view.findAll('[data-personal=row]')).toHaveLength(1);
  await view.get('[data-testid=personal-expand]').trigger('click');
  expect(view.findAll('[data-personal=row]')).toHaveLength(2);
  view.unmount();
});
