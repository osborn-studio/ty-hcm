// 只显示当前会话实际获权的入口。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import Home from '../index.vue';

vi.mock('../personal-scopes.vue', () => ({
  default: { template: '<section></section>' },
}));
const access = vi.hoisted(() => ({
  accessCodes: [] as string[],
  accessMenus: [] as { path: string }[],
}));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => access,
  useUserStore: () => ({
    userInfo: { realname: '验证用户', roles: ['hcm:role:read'] },
  }),
}));

// 所有情形使用同一导航替身。
const options = {
  global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } },
};

// 两个来源缺少任意一个均保持受限。
it('不能按角色名称或单独功能码展示管理入口', () => {
  const limited = mount(Home, options);
  expect(limited.text()).toContain('hcm.home.restricted');
  expect(limited.text()).not.toContain('hcm.home.roles');
  limited.unmount();

  access.accessCodes = ['hcm:role:read'];
  const noMenu = mount(Home, options);
  expect(noMenu.text()).not.toContain('hcm.home.roles');
  noMenu.unmount();
});

// 同时满足服务端的菜单及功能结果后显示管理入口。
it('可见菜单与读取授权齐备时显示管理入口', () => {
  access.accessCodes = ['hcm:role:read'];
  access.accessMenus = [{ path: '/hcm/roles' }];
  const view = mount(Home, options);
  expect(view.text()).toContain('hcm.home.roles');
  view.unmount();
});
