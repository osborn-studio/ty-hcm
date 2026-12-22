// 从原 Holo 组织页验证日期回读、核准抽屉和通用写入口切换。
import { shallowRef } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { beforeEach, expect, it, vi } from 'vitest';

import OrganizationPage from '../index.vue';

const api = vi.hoisted(() => ({
  ReadTree: vi.fn(),
  PreviewOrg: vi.fn(),
  ApplyOrg: vi.fn(),
  listDirectory: vi.fn(),
  saveDirectory: vi.fn(),
  edit: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseOrg: api } }));
vi.mock('#/api/composables/enterprise-roles', () => ({
  listDefinitions: vi.fn(),
}));
vi.mock('#/api/composables/directory', () => api);
vi.mock('#/stores/authentication.store', () => ({ useAuthStore: () => ({}) }));
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('@vben/stores', () => ({
  useUserStore: () => ({ userInfo: { id: 1 } }),
  useAccessStore: () => ({
    accessCodes: [
      'directory:org:read',
      'directory:org:write',
      'hcm:books:enabled',
    ],
  }),
}));
// 仅隔离页面外壳和不相关资源，组织列表、工具栏与抽屉使用原组件。
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
  useVbenDrawer: () => [
    { template: '<div />' },
    { open: api.edit, close: vi.fn() },
  ],
}));
vi.mock('../org-drawer.vue', () => ({ default: { template: '<div />' } }));
vi.mock('../../user/list/user-business.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('../../../directory/business-actions.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('../../../permission/role/role-members.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('../../../permission/role/role-workspace.vue', () => ({
  default: { template: '<div />' },
}));
// 保留原表格与目录之间的行定位和事件。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: () => {
    const rows = shallowRef([]);
    const grid = {
      reloadData: (value: []) => {
        rows.value = value;
      },
      setAllTreeExpand: vi.fn(),
    };
    return [
      {
        setup: () => ({ rows }),
        template:
          '<div v-for="row in rows"><slot name="actions" :row="row" /></div>',
      },
      { grid },
    ];
  },
}));
const node = { id: 8, status: 'ON', name: '集团', code: 'HQ' };
const approval = {
  approvalId: 'A',
  action: 'CREATE',
  parentId: 8,
  name: '甲品牌',
  effectiveOn: '2026-01-21',
};
const today = {
  managed: true,
  day: '2026-01-20',
  today: '2026-01-20',
  guardVersion: '9',
  items: [{ node, kind: 'GROUP' }],
  approvals: [approval],
};
beforeEach(() => {
  vi.resetAllMocks();
  api.ReadTree.mockResolvedValue(today);
  api.listDirectory.mockResolvedValue({ items: [node] });
  api.PreviewOrg.mockResolvedValue({
    approval,
    after: '集团 / 甲品牌',
    effectiveAt: '2026-01-20T16:00:00Z',
    guardVersion: '9',
  });
  api.ApplyOrg.mockResolvedValue({ id: 9, version: '2' });
});
// 完整加载原组织页。
async function page() {
  const view = mount(OrganizationPage, {
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
  await flushPromises();
  return view;
}
it('未接入企业沿用原组织目录及原新增按钮', async () => {
  api.ReadTree.mockResolvedValue({ managed: false });
  const view = await page();
  expect(view.find('[data-testid="org-day"]').exists()).toBe(false);
  await view.get('[data-testid="create"]').trigger('click');
  expect(api.edit).toHaveBeenCalledOnce();
  view.unmount();
});
it('历史只读，返回今天再确认独立核准，回读企业树且不调用通用写入口', async () => {
  const view = await page();
  expect(view.find('[data-testid="create"]').exists()).toBe(false);
  expect(view.find('[data-testid="edit"]').exists()).toBe(false);
  api.ReadTree.mockResolvedValueOnce({ ...today, day: '2026-01-11' });
  await view.get('[data-testid="org-day"]').setValue('2026-01-11');
  await flushPromises();
  expect(api.ReadTree).toHaveBeenLastCalledWith({ day: '2026-01-11' });
  expect(view.find('[data-testid="org-review"]').exists()).toBe(false);
  await view.get('[data-testid="org-today"]').trigger('click');
  await flushPromises();
  // 从当天节点发起，未经确认不写入。
  await view.get('[data-testid="org-review"]').trigger('click');
  view.getComponent(Select).vm.$emit('update:value', 'A');
  await view.vm.$nextTick();
  await view.get('[data-testid="org-preview"]').trigger('click');
  await flushPromises();
  expect(api.ApplyOrg).not.toHaveBeenCalled();
  await view.get('[data-testid="org-confirm"]').trigger('click');
  await flushPromises();
  expect(api.ApplyOrg).toHaveBeenCalledOnce();
  expect(api.ReadTree).toHaveBeenCalledTimes(4);
  expect(api.saveDirectory).not.toHaveBeenCalled();
  expect(api.edit).not.toHaveBeenCalled();
  expect(view.find('[data-testid="org-approval-drawer"]').exists()).toBe(false);
  view.unmount();
});
it('核准来源切换为通用目录后，原树重新显示首批数据', async () => {
  const view = await page();
  api.ReadTree.mockResolvedValueOnce({ managed: false });
  await view.get('[data-testid="refresh"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="org-day"]').exists()).toBe(false);
  expect(view.find('[data-testid="edit"]').exists()).toBe(true);
  view.unmount();
});
it('观察日不可读时清空树并支持直接返回企业当天', async () => {
  const view = await page();
  api.ReadTree.mockRejectedValueOnce({ code: 422 });
  await view.get('[data-testid="org-day"]').setValue('2000-01-01');
  await flushPromises();
  expect(view.find('[data-testid="load-error"]').exists()).toBe(true);
  expect(view.find('[data-testid="org-review"]').exists()).toBe(false);
  await view.get('[data-testid="org-today"]').trigger('click');
  await flushPromises();
  expect(api.ReadTree).toHaveBeenLastCalledWith({ day: '' });
  expect(view.find('[data-testid="org-day"]').exists()).toBe(true);
  view.unmount();
});
it('重新查询若失权，不保留核准内容或通用新增入口', async () => {
  const view = await page();
  await view.get('[data-testid="org-review"]').trigger('click');
  api.ReadTree.mockRejectedValueOnce({ code: 403 });
  await view.get('[data-testid="refresh"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="no-access"]').exists()).toBe(true);
  expect(view.find('[data-testid="org-approval-drawer"]').exists()).toBe(false);
  expect(view.find('[data-testid="create"]').exists()).toBe(false);
  view.unmount();
});
