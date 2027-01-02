// 原用户目录中授权核查入口的准入、选账与失权清屏。
import { reactive } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import Users from '../../opm/user/list/index.vue';

const api = vi.hoisted(() => ({ ReadAccess: vi.fn(), listDirectory: vi.fn() }));
const grants = [
  'directory:user:read',
  'directory:user:write',
  'hcm:books:enabled',
  'hcm:account:manage',
  'hcm:role:manage',
];
const access = reactive({ accessCodes: [...grants] });
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
vi.mock('#/api/composables/directory', () => api);
vi.mock('#/stores/authentication.store', () => ({ useAuthStore: () => ({}) }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => access,
  useUserStore: () => ({ userInfo: { id: 7 } }),
}));
// 保留原目录和真实权限详情，其他资源只作占位。
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<div><slot /></div>' },
  useVbenDrawer: () => [{ template: '<div />' }, { close: vi.fn() }],
}));
vi.mock('../../directory/business-actions.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('../../opm/user/list/user-drawer.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('../../opm/user/list/user-business.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('../../permission/role/role-members.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('../../permission/role/role-workspace.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: () => [
    {
      template:
        '<div><slot name="actions" :row="{id:12,status:\'NORMAL\'}" /></div>',
    },
    {},
  ],
}));
// 真实选账代次与权限面板同账，选择结束后销毁测试会话。
beforeEach(() => {
  vi.resetAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('4');
  api.listDirectory.mockResolvedValue({
    items: [{ id: 12, status: 'NORMAL', realname: '甲方' }],
  });
  api.ReadAccess.mockResolvedValue({
    userId: 12,
    bookId: '4',
    guardVersion: '3',
    revision: '7',
    timeZone: 'UTC',
  });
});
afterEach(() => bookEpoch.logout());
// 仅模拟用户行，权限快照要等主动打开后再获取。
async function page(codes: string[]) {
  access.accessCodes = codes;
  const view = mount(Users, {
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
  await flushPromises();
  return view;
}
it('点击后核查当前用户，原编辑保留；失权立即撤下旧记录', async () => {
  const view = await page([...grants]);
  expect(api.ReadAccess).not.toHaveBeenCalled();
  expect(view.find('[data-testid="edit"]').exists()).toBe(true);
  await view.get('[data-testid="access-detail"]').trigger('click');
  await flushPromises();
  expect(api.ReadAccess).toHaveBeenCalledWith({ userId: 12 });
  expect(view.find('[data-testid="access-current"]').exists()).toBe(true);
  access.accessCodes = ['hcm:books:enabled', 'directory:user:read'];
  await view.vm.$nextTick();
  expect(view.find('[data-testid="access-drawer"]').exists()).toBe(false);
  view.unmount();
});
it('未选账或任一管理条件缺失时不打开核查与直授', async () => {
  const sets = grants.map((removing) =>
    grants.filter((code) => code !== removing),
  );
  for (const codes of [...sets, [...grants, 'hcm:books:required']]) {
    const view = await page(codes);
    expect(view.find('[data-testid="access-detail"]').exists()).toBe(false);
    view.unmount();
  }
  expect(api.ReadAccess).not.toHaveBeenCalled();
});

it('同一用户列表刷新保留核查界面，目标离开列表立即清空', async () => {
  const view = await page([...grants]);
  await view.get('[data-testid="access-detail"]').trigger('click');
  await flushPromises();
  const again = [{ id: 12, status: 'NORMAL', realname: '甲方' }];
  api.listDirectory.mockResolvedValue({ items: again });
  await view.get('[data-testid="refresh"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="access-current"]').exists()).toBe(true);
  api.listDirectory.mockResolvedValue({ items: [] });
  await view.get('[data-testid="refresh"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="access-drawer"]').exists()).toBe(false);
  view.unmount();
});
