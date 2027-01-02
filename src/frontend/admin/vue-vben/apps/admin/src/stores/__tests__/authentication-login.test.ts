// 口令登录的现有行为。抽出公共步骤前后都要通过，防止影响口令登录。
import { useAccessStore, useUserStore } from '@vben/stores';

import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { useAuthStore } from '../authentication.store';
import { bookEpoch } from '../book-epoch';

// 只替换接口、路由和提示，令牌仓库与会话代次用真实代码。
const api = vi.hoisted(() => ({
  codes: vi.fn(),
  login: vi.fn(),
  logout: vi.fn(),
  me: vi.fn(),
  notify: { error: vi.fn(), success: vi.fn() },
  routes: vi.fn(),
}));
// 停在登录页，只记录去向。
const nav = vi.hoisted(() => ({
  currentRoute: { value: { fullPath: '/auth/login', path: '/auth/login' } },
  push: vi.fn(),
  replace: vi.fn(),
}));
vi.mock('#/api/composables', () => ({
  fetchMyPermissionCode: api.codes,
  fetchNavigation: api.routes,
  fetchUserProfile: api.me,
  loginMutation: { execute: api.login },
  logoutMutation: { execute: api.logout },
  refreshTokenMutation: { execute: vi.fn() },
}));
// 路由只记录去向，不加载真实页面。
vi.mock('#/router', () => ({ resetRoutes: vi.fn(), router: nav }));
vi.mock('#/plugins/vue-query', () => ({ queryClient: { clear: vi.fn() } }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({ notification: api.notify }));
vi.mock('../password', () => ({ encryptPassword: () => 'cipher' }));

// 虚构令牌，有效期按秒。
const tokens = {
  access_token: 'token-a',
  expires_in: '900',
  refresh_expires_in: '86400',
  refresh_token: 'renew-a',
};
const form = { password: 'typed', username: 'sample' };

// 每条从没有登录的状态开始。
beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  localStorage.clear();
  bookEpoch.sync();
  setActivePinia(createPinia());
  // 默认是普通在职员工。
  api.login.mockResolvedValue(tokens);
  api.routes.mockResolvedValue({ items: [] });
  api.me.mockResolvedValue({ homePath: '/app/workbench', realname: '示例甲' });
  api.codes.mockResolvedValue({ codes: ['one'] });
});
afterEach(() => vi.useRealTimers());

it('口令登录写入令牌、权限码和新代次，再进入首页', async () => {
  // 每次登录都要换新的会话标记。
  const before = bookEpoch.capture()?.login;
  await useAuthStore().authLogin(form);
  const access = useAccessStore();
  expect(api.login).toHaveBeenCalledWith({
    grant_type: 'password',
    password: 'cipher',
    username: 'sample',
  });
  // 有效期换成绝对时间，续期令牌一起写入。
  expect(access.accessToken).toBe('token-a');
  expect(access.refreshToken).toBe('renew-a');
  expect(access.accessTokenExpireTime).toBe(Date.now() + 900_000);
  expect(access.accessCodes).toEqual(['one']);
  expect(bookEpoch.capture()?.login).not.toBe(before);
  // 姓名来自服务器，不来自登录表单。
  expect(useUserStore().userInfo?.realname).toBe('示例甲');
  expect(nav.push).toHaveBeenCalledWith('/app/workbench');
  expect(api.notify.success).toHaveBeenCalledOnce();
});

it('待入职专用账号直接进本人页面，不读取成员资料', async () => {
  api.routes.mockResolvedValue({
    items: [
      {
        // 唯一的入口是「我的入职」。
        children: [{ name: 'MyEntry', path: '/app/my-entry' }],
        name: 'EntryHome',
        path: '/app',
        redirect: '/app/my-entry',
      },
    ],
  });
  // 菜单只有本人入口。
  await useAuthStore().authLogin(form);
  // 专用账号没有成员身份，不应请求资料和权限码。
  expect(nav.replace).toHaveBeenCalledWith('/app/my-entry');
  expect(api.me).not.toHaveBeenCalled();
  expect(api.codes).not.toHaveBeenCalled();
});

it('口令不对时说明原因，不留下令牌', async () => {
  api.login.mockRejectedValue({ message: '账号或口令不对', reason: 'X' });
  const result = await useAuthStore().authLogin(form);
  expect(result).toBeNull();
  expect(useAccessStore().accessToken).toBeNull();
  // 提示沿用服务器给出的文字。
  expect(api.notify.error).toHaveBeenCalledWith(
    expect.objectContaining({ description: '账号或口令不对' }),
  );
  expect(useAuthStore().loginLoading).toBe(false);
});

it('登录后资料读不到时撤回登录', async () => {
  api.me.mockRejectedValue(new Error('offline'));
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  await useAuthStore().authLogin(form);
  // 不能留下一半的登录状态。
  expect(useAccessStore().accessToken).toBeNull();
  expect(nav.push).not.toHaveBeenCalled();
  log.mockRestore();
});

it('退出会通知服务器，再停在登录页', async () => {
  await useAuthStore().authLogin(form);
  nav.currentRoute.value = { fullPath: '/app/x', path: '/app/x' };
  await useAuthStore().logout(false);
  // 主动退出不带回原页面地址。
  expect(api.logout).toHaveBeenCalledOnce();
  expect(useAccessStore().accessToken).toBeNull();
  expect(nav.replace).toHaveBeenCalledWith({ path: '/auth/login', query: {} });
  nav.currentRoute.value = { fullPath: '/auth/login', path: '/auth/login' };
});
