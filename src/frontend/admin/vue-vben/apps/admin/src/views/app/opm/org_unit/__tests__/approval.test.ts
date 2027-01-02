// 从原树节点选真实核准件，影响预览与确认必须共用同一申请。
import type { OrgTree } from '#/api/composables/enterprise-org';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { beforeEach, expect, it, vi } from 'vitest';

import ApprovalDrawer from '../approval-drawer.vue';

const api = vi.hoisted(() => ({ PreviewOrg: vi.fn(), ApplyOrg: vi.fn() }));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseOrg: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

// 同一批中混有其他节点的核准件，不能按同名或操作类型放行。
const row = { id: 32, name: '南店', status: 'ON' };
const change = {
  approvalId: 'M1',
  action: 'MOVE',
  orgId: 32,
  parentId: 8,
  name: '南店',
  effectiveOn: '2026-02-01',
  reason: '迁移品牌',
};
const approvals = [
  change,
  { ...change, approvalId: 'M2', orgId: 31, parentId: 32 },
  { ...change, approvalId: 'A', action: 'CREATE', orgId: 0, parentId: 32 },
  { ...change, approvalId: 'B', action: 'CREATE', parentId: 8 },
  ...['DISABLE', 'MERGE', 'UPDATE'].map((action) => ({
    ...change,
    approvalId: action,
    action,
  })),
];
const tree = {
  managed: true,
  guardVersion: '77301901487933726',
  today: '2026-01-20',
  day: '2026-01-20',
  approvals,
} as OrgTree;
const impact = {
  approval: change,
  guardVersion: tree.guardVersion,
  before: '集团 / 甲 / 南店',
  after: '集团 / 乙 / 南店',
  descendants: 3,
  books: 2,
  scheduled: true,
  effectiveAt: '2026-01-31T16:00:00Z',
  warnings: ['其他映射待复核'],
};
const preview = '[data-testid="org-preview"]';
const confirm = '[data-testid="org-confirm"]';

// 保留真实选择和确认逻辑，仅替换传送到页面外的容器。
function drawer(snapshot = tree) {
  return mount(ApprovalDrawer, {
    props: { row, tree: snapshot },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
}
beforeEach(() => {
  vi.resetAllMocks();
  api.PreviewOrg.mockResolvedValue(impact);
  api.ApplyOrg.mockResolvedValue({ id: 32, version: '3' });
});

it('新增按上级，其他按源节点，伪造的编号不能预览', async () => {
  const view = drawer();
  const picker = view.getComponent(Select);
  expect(picker.props('options')?.map((item) => item.value)).toEqual([
    'M1',
    'A',
    'DISABLE',
    'MERGE',
    'UPDATE',
  ]);
  picker.vm.$emit('update:value', 'M2');
  await view.vm.$nextTick();
  await view.get(preview).trigger('click');
  expect(api.PreviewOrg).not.toHaveBeenCalled();
  expect(view.find('[data-testid="org-confirm"]').exists()).toBe(false);
  view.unmount();
});

// 真实预览必须经显式选择触发。
async function reviewed() {
  const view = drawer();
  view.getComponent(Select).vm.$emit('update:value', 'M1');
  await view.vm.$nextTick();
  await view.get(preview).trigger('click');
  await flushPromises();
  return view;
}
it('核准件只读，前后完整路径、预约及提示可见，确认原文并防双击', async () => {
  const view = await reviewed();
  expect(api.PreviewOrg).toHaveBeenCalledWith({
    approvalId: 'M1',
    guardVersion: tree.guardVersion,
    requestKey: expect.any(String),
  });
  for (const value of [
    impact.before,
    impact.after,
    impact.effectiveAt,
    change.reason,
    '其他映射待复核',
    'orgScheduled',
  ])
    expect(view.text()).toContain(value);
  expect(api.ApplyOrg).not.toHaveBeenCalled();
  const button = view.get(confirm);
  await Promise.all([button.trigger('click'), button.trigger('click')]);
  await flushPromises();
  expect(api.ApplyOrg).toHaveBeenCalledTimes(1);
  expect(api.ApplyOrg).toHaveBeenCalledWith(api.PreviewOrg.mock.calls[0]?.[0]);
  expect(view.emitted('saved')).toHaveLength(1);
  view.unmount();
});
it.each([
  { guardVersion: '149' },
  { approval: { ...change, approvalId: 'M2' } },
  { approval: { ...change, parentId: 91 } },
  { after: '' },
])('预览与原件或企业版本不符时拒绝确认 %o', async (delta) => {
  api.PreviewOrg.mockResolvedValue({ ...impact, ...delta });
  const view = await reviewed();
  expect(view.find('[data-testid="org-confirm"]').exists()).toBe(false);
  expect(api.ApplyOrg).not.toHaveBeenCalled();
  view.unmount();
});
it('失权清空详情并请求目录清屏', async () => {
  api.ApplyOrg.mockRejectedValue({ code: 403 });
  const view = await reviewed();
  await view.get(confirm).trigger('click');
  await flushPromises();
  expect(view.emitted('denied')).toHaveLength(1);
  expect(view.find('[data-testid="org-confirm"]').exists()).toBe(false);
  view.unmount();
});
it('预览后版本冲突必须回读', async () => {
  api.ApplyOrg.mockRejectedValue({ code: 409 });
  const view = await reviewed();
  await view.get(confirm).trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="org-confirm"]').exists()).toBe(false);
  expect(view.text()).toContain('stale');
  view.unmount();
});
it('历史与预约日期均不开放核准件', () => {
  for (const day of ['2026-01-19', '2026-01-21']) {
    const view = drawer({ ...tree, day });
    expect(view.findComponent(Select).exists()).toBe(false);
    expect(view.find('[data-testid="org-preview"]').exists()).toBe(false);
    view.unmount();
  }
});
