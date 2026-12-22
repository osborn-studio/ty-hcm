// 管理范围状态只决定提示内容，不能授予界面能力。
import { nextTick, reactive } from 'vue';

import { mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Home from '../index.vue';

// 会话替身。store 模块在导入前即被替换。
const session = vi.hoisted(() => ({
  access: {
    accessCodes: [] as string[],
    accessMenus: [] as { path: string }[],
  },
  user: { userInfo: null as null | Record<string, unknown> },
}));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => session.access,
  useUserStore: () => session.user,
}));

// 所有情形使用同一导航替身。
const options = {
  global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } },
};

// 每个用例从一份可响应的会话开始，便于模拟状态变化。
beforeEach(() => {
  session.access = reactive({ accessCodes: [], accessMenus: [] });
  session.user = reactive({ userInfo: { realname: '验证用户' } });
});

/** 模拟旧会话留下的菜单与功能码。 */
function grantLegacyAccess() {
  session.access.accessCodes = ['hcm:role:read'];
  session.access.accessMenus = [{ path: '/hcm/roles' }];
}

/** 写入本人信息中的管理范围字段。 */
function setScope(
  managementState: null | string | undefined,
  managementBookName = '',
) {
  session.user.userInfo = {
    realname: '验证用户',
    roles: ['platform:admin'],
    managementBookName,
    managementState,
  };
}

/** 断言只显示对应说明：旧菜单、功能码和遗留名称均不生效。 */
function expectRestricted(managementState: string, statusKey: string) {
  grantLegacyAccess();
  setScope(managementState, '遗留账套');
  const view = mount(Home, options);
  expect(view.text()).toContain(statusKey);
  expect(view.text()).not.toContain('hcm.home.roles');
  expect(view.text()).not.toContain('遗留账套');
  expect(view.find('a').exists()).toBe(false);
  view.unmount();
}

/** 断言不显示账套名称与管理入口，只给出通用受限说明。 */
function expectHidden() {
  const view = mount(Home, options);
  expect(view.text()).toContain('hcm.home.restricted');
  expect(view.text()).not.toContain('hcm.home.book');
  expect(view.text()).not.toContain('杭州示例账套');
  expect(view.text()).not.toContain('hcm.home.roles');
  expect(view.find('a').exists()).toBe(false);
  view.unmount();
}

// 未分配时保留受限登录，只提示原因。
it('未分配管理范围时提示原因并隐藏名称与管理入口', () => {
  expectRestricted('UNASSIGNED', 'hcm.home.unassigned');
});

// 多个范围待选择时不取第一条，只提示原因。
it('多个管理范围待选择时提示原因并隐藏名称与管理入口', () => {
  expectRestricted('SELECTION_REQUIRED', 'hcm.home.selectionRequired');
});

// 有效范围在菜单、功能码和名称齐备时展示账套名称与管理入口。
it('管理范围有效且授权齐备时显示账套名称与管理入口', () => {
  grantLegacyAccess();
  setScope('ACTIVE', '杭州示例账套');
  const view = mount(Home, options);
  expect(view.text()).toContain('hcm.home.book');
  expect(view.text()).toContain('杭州示例账套');
  expect(view.text()).toContain('hcm.home.roles');
  expect(view.text()).not.toContain('hcm.home.restricted');
  view.unmount();
});

// 有效范围缺少菜单时不显示名称与入口。
it('管理范围有效但缺少菜单时不显示名称与管理入口', () => {
  setScope('ACTIVE', '杭州示例账套');
  session.access.accessCodes = ['hcm:role:read'];
  expectHidden();
});

// 有效范围缺少功能码时不显示名称与入口。
it('管理范围有效但缺少功能码时不显示名称与管理入口', () => {
  setScope('ACTIVE', '杭州示例账套');
  session.access.accessMenus = [{ path: '/hcm/roles' }];
  expectHidden();
});

// 没有唯一有效的账套名称时不显示名称与入口。
it('管理范围有效但缺少账套名称时不显示名称与管理入口', () => {
  grantLegacyAccess();
  setScope('ACTIVE');
  expectHidden();
});

// 旧版会话不含管理范围字段，仍按菜单和功能码显示入口，没有名称。
it('缺少管理范围字段时沿用菜单和功能码判定', () => {
  grantLegacyAccess();
  session.user.userInfo = { realname: '验证用户', roles: [] };
  const view = mount(Home, options);
  expect(view.text()).toContain('hcm.home.roles');
  expect(view.text()).not.toContain('hcm.home.book');
  view.unmount();
});

// 空串、null 和 undefined 同样视为普通成员：按授权显示入口，不显示名称。
it.each([undefined, '', null])(
  '管理范围状态为 %s 时沿用授权判定且不显示名称',
  (managementState) => {
    grantLegacyAccess();
    setScope(managementState, '杭州示例账套');
    const view = mount(Home, options);
    expect(view.text()).toContain('hcm.home.roles');
    expect(view.text()).not.toContain('hcm.home.book');
    expect(view.text()).not.toContain('杭州示例账套');
    view.unmount();
  },
);

// 普通成员未获授权时仍显示通用受限说明。
it('管理范围状态为空且未获授权时保持通用受限说明', () => {
  setScope('', '杭州示例账套');
  expectHidden();
});

// 未定义的取值一律受限，不因旧菜单和功能码放开。
it.each(['active', 'REVOKED', ' ACTIVE ', 'constructor'])(
  '未识别的管理范围状态 %s 保持受限',
  (managementState) => {
    expectRestricted(managementState, 'hcm.home.restricted');
  },
);

// 非字符串取值同样不属于已定义状态。
it('管理范围状态不是字符串时保持受限', () => {
  grantLegacyAccess();
  session.user.userInfo = {
    realname: '验证用户',
    managementBookName: '杭州示例账套',
    managementState: 1,
  };
  expectHidden();
});

// 撤销范围后旧菜单和功能码可能仍在，名称与入口必须随状态一起清空。
it('管理范围由有效变为未分配时清空旧名称和管理入口', async () => {
  grantLegacyAccess();
  setScope('ACTIVE', '杭州示例账套');
  const view = mount(Home, options);
  expect(view.text()).toContain('杭州示例账套');
  expect(view.find('a').exists()).toBe(true);

  // 模拟撤销范围后重新读取本人信息。
  setScope('UNASSIGNED');
  await nextTick();
  expect(view.text()).toContain('hcm.home.unassigned');
  expect(view.text()).not.toContain('hcm.home.book');
  expect(view.text()).not.toContain('杭州示例账套');
  expect(view.find('a').exists()).toBe(false);

  // 再次获得范围时只显示新名称。
  setScope('ACTIVE', '苏州示例账套');
  await nextTick();
  expect(view.text()).toContain('苏州示例账套');
  expect(view.text()).not.toContain('杭州示例账套');
  expect(view.find('a').exists()).toBe(true);
  view.unmount();
});

// 工作台仅接入本人查询，独立组件的权限结果由自身验证。
vi.mock('../personal-scopes.vue', () => ({
  default: { template: '<section data-personal-panel></section>' },
}));
it('工作台提供本人数据边界', () => {
  const view = mount(Home, options);
  expect(view.find('[data-personal-panel]').exists()).toBe(true);
  view.unmount();
});
