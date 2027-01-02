// 飞书登录成功后怎样使用令牌。重点是换人时的先后顺序，以及不影响同一人的其他标签页。
import { DEFAULT_HOME_PATH } from '@vben/constants';
import { useAccessStore } from '@vben/stores';

import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { useAuthStore } from '../authentication.store';
import { BookEpoch, bookEpoch } from '../book-epoch';
import { autoHeld, holdAuto, releaseAuto } from '../feishu/auto-login';

// 接口和路由用替身，令牌仓库和会话代次用真实代码。
const api = vi.hoisted(() => ({
  login: vi.fn(),
  logout: vi.fn(),
  me: vi.fn(),
  notify: { error: vi.fn(), success: vi.fn() },
  owner: vi.fn(),
  renew: vi.fn(),
  revoke: vi.fn(),
  routes: vi.fn(),
}));
// 停在飞书处理页，只记录去向。
const nav = vi.hoisted(() => ({
  currentRoute: { value: { fullPath: '/auth/feishu', path: '/auth/feishu' } },
  push: vi.fn(),
  replace: vi.fn(),
}));
vi.mock('#/api/composables', () => ({
  fetchMyPermissionCode: async () => ({ codes: ['one'] }),
  fetchNavigation: api.routes,
  fetchUserProfile: api.me,
  loginMutation: { execute: api.login },
  logoutMutation: { execute: api.logout },
  refreshTokenMutation: { execute: api.renew },
}));
const phone = vi.hoisted(() => ({ inside: false })); // 是不是在飞书手机里
vi.mock('#/stores/feishu/phone', () => ({
  isFeishuPhone: () => phone.inside,
}));
// 旧令牌的处理不走公共请求，避免触发续期和自动退出。
vi.mock('#/api/composables/feishu', () => ({
  revokeSession: api.revoke,
  sessionOwner: api.owner,
}));
vi.mock('#/router', () => ({ resetRoutes: vi.fn(), router: nav }));
vi.mock('#/plugins/vue-query', () => ({ queryClient: { clear: vi.fn() } }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}${JSON.stringify(values)}` : key,
}));
vi.mock('ant-design-vue', () => ({ notification: api.notify }));
vi.mock('../password', () => ({ encryptPassword: () => 'cipher' }));

/** 虚构令牌。 */
function tokens(name: string) {
  return {
    access_token: `token-${name}`,
    expires_in: '900',
    refresh_expires_in: '86400',
    refresh_token: `renew-${name}`,
  };
}

/** 已经登录，返回另一个标签页看到的会话代次。 */
function signedIn(name: string, left = 600_000) {
  const access = useAccessStore();
  bookEpoch.login();
  // 写入一份还没到期的登录。
  access.setAccessToken(`token-${name}`);
  access.setRefreshToken(`renew-${name}`);
  access.setAccessTokenExpireTime(Date.now() + left);
  access.setRefreshTokenExpireTime(Date.now() + 80_000_000);
  return new BookEpoch(bookEpoch.key);
}

// 每条从没有登录的状态开始。
beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  localStorage.clear();
  bookEpoch.sync();
  setActivePinia(createPinia());
  // 测试环境没有装落盘插件，续期时会调用它。
  Object.assign(useAccessStore(), { $persist: vi.fn() });
  // 串行锁在测试环境没有，直接执行。
  Object.defineProperty(navigator, 'locks', {
    configurable: true,
    value: { request: (_: string, run: () => unknown) => run() },
  });
  api.routes.mockResolvedValue({ items: [] });
  api.me.mockResolvedValue({ homePath: '/app/workbench', realname: '示例甲' });
  api.revoke.mockResolvedValue(undefined);
  nav.currentRoute.value = { fullPath: '/auth/feishu', path: '/auth/feishu' };
});
afterEach(() => {
  phone.inside = false;
  vi.useRealTimers();
});

// 以下先看没有旧登录的情况。
it('首次用飞书登录，直接进入要回到的页面', async () => {
  holdAuto();
  const auth = useAuthStore();
  await auth.enterFeishu(tokens('a'), { target: '/app/personnel' });
  expect(useAccessStore().accessToken).toBe('token-a');
  expect(nav.replace).toHaveBeenCalledWith('/app/personnel');
  // 没有旧令牌就没有要退出的。用过飞书登录后，恢复自动登录。
  expect(api.revoke).not.toHaveBeenCalled();
  expect(autoHeld()).toBe(false);
});

it('没有指定页面时进入服务器给的首页', async () => {
  await useAuthStore().enterFeishu(tokens('a'), {});
  expect(nav.replace).toHaveBeenCalledWith('/app/workbench');
});

// 手机上先到哪一页要等菜单下发才知道，交给路由守卫决定。
it('飞书手机里没有指定页面时，由守卫按菜单决定首页', async () => {
  phone.inside = true;
  await useAuthStore().enterFeishu(tokens('a'), {});
  expect(nav.replace).toHaveBeenCalledWith(DEFAULT_HOME_PATH);
  // 指定了页面就直接去，不被首页顶掉。
  await useAuthStore().enterFeishu(tokens('b'), { target: '/app/my-profile' });
  expect(nav.replace).toHaveBeenLastCalledWith('/app/my-profile');
});

it('旧令牌属于别人时，先退出旧的再写入新的', async () => {
  const other = signedIn('old');
  const access = useAccessStore();
  api.revoke.mockImplementation(async () => {
    // 退出旧的时，新令牌还没有写入。
    expect(access.accessToken).toBe('token-old');
  });
  await useAuthStore().enterFeishu(tokens('new'), {});
  expect(api.revoke).toHaveBeenCalledOnce();
  expect(api.revoke).toHaveBeenCalledWith('token-old');
  expect(access.accessToken).toBe('token-new');
  expect(access.refreshToken).toBe('renew-new');
  // 上一个人的标签页要失效，不能继续显示他的资料。
  expect(other.changed()).toBe('lost');
  expect(other.available()).toBe(true);
});

it('换人时直接换成新的会话标记，其他标签页看不到没有登录的空档', async () => {
  signedIn('old');
  // 浏览器把每次改动逐条同步给其他标签页，先删再写会让它们停在核实页。
  const remove = vi.spyOn(bookEpoch, 'logout');
  await useAuthStore().enterFeishu(tokens('new'), {});
  expect(remove).not.toHaveBeenCalled();
  remove.mockRestore();
});

it('旧令牌已经失效、退出接口报错时，照样登录新的人', async () => {
  signedIn('old');
  api.revoke.mockRejectedValue({ code: 401 });
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  await useAuthStore().enterFeishu(tokens('new'), {});
  expect(useAccessStore().accessToken).toBe('token-new');
  // 日志里不能有令牌。
  expect(JSON.stringify(log.mock.calls)).not.toContain('token-');
  log.mockRestore();
});

// 绑定前已经用口令登录过。
it('同一个人刚绑定完，沿用原令牌，其他标签页不受影响', async () => {
  const other = signedIn('mine');
  api.owner.mockResolvedValue(7);
  await useAuthStore().enterFeishu(tokens('new'), { bound: true });
  expect(useAccessStore().accessToken).toBe('token-mine');
  expect(other.changed()).toBe('same');
  // 多出来的新会话要退掉，不留在服务器上。
  expect(api.revoke).toHaveBeenCalledOnce();
  expect(api.revoke).toHaveBeenCalledWith('token-new');
});

// 共用电脑时会出现。
it('绑定的账号与当前登录不是同一个人时，按换人处理', async () => {
  signedIn('old');
  // 两个令牌查出来的编号不同。
  api.owner.mockImplementation(async (token: string) =>
    token === 'token-old' ? 7 : 8,
  );
  await useAuthStore().enterFeishu(tokens('new'), { bound: true });
  expect(api.revoke).toHaveBeenCalledOnce();
  expect(api.revoke).toHaveBeenCalledWith('token-old');
  expect(useAccessStore().accessToken).toBe('token-new');
});

it('查不出当前登录是谁时，不当作同一个人', async () => {
  signedIn('old');
  api.owner.mockResolvedValue(undefined);
  await useAuthStore().enterFeishu(tokens('new'), { bound: true });
  expect(useAccessStore().accessToken).toBe('token-new');
});

// 专用账号没有其他页面可去。
it('待入职专用账号只进「我的入职」，不去要回到的页面', async () => {
  api.routes.mockResolvedValue({
    items: [
      {
        children: [{ name: 'MyEntry', path: '/app/my-entry' }],
        name: 'EntryHome',
        path: '/app',
        redirect: '/app/my-entry',
      },
    ],
  });
  // 带了别的页面也不去。
  await useAuthStore().enterFeishu(tokens('a'), { target: '/app/personnel' });
  expect(nav.replace).toHaveBeenCalledOnce();
  expect(nav.replace).toHaveBeenCalledWith('/app/my-entry');
});

it('登录后资料读不到时撤回，并留在当前页说明', async () => {
  api.me.mockRejectedValue(new Error('offline'));
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  await expect(
    useAuthStore().enterFeishu(tokens('a'), {}),
  ).rejects.toMatchObject({ reason: 'SIGN_IN_FAILED' });
  expect(useAccessStore().accessToken).toBeNull();
  // 飞书处理页自己决定去哪里，这里不跳转，也不把处理页当作原页面。
  expect(nav.replace).not.toHaveBeenCalled();
  log.mockRestore();
});

it('返回里没有令牌时不写入', async () => {
  await expect(
    useAuthStore().enterFeishu({ ...tokens('a'), access_token: '' }, {}),
  ).rejects.toMatchObject({ reason: 'SIGN_IN_FAILED' });
  expect(useAccessStore().accessToken).toBeNull();
});

it('退出和口令登录后都不再自动用飞书登录', async () => {
  signedIn('mine');
  await useAuthStore().logout(false);
  expect(autoHeld()).toBe(true);
  releaseAuto();
  // 本人选了口令，失效后也由本人再选。
  api.login.mockResolvedValue(tokens('a'));
  await useAuthStore().authLogin({ password: 'typed', username: 'sample' });
  expect(autoHeld()).toBe(true);
});

it('本人解绑后退出本地登录，不再请求已失效的退出接口', async () => {
  signedIn('mine');
  nav.currentRoute.value = { fullPath: '/app/x', path: '/app/x' };
  await useAuthStore().leaveFeishu();
  expect(api.logout).not.toHaveBeenCalled();
  expect(useAccessStore().accessToken).toBeNull();
  // 停在登录页，不带回原页面，也不自动再登录。
  expect(nav.replace).toHaveBeenCalledWith({ path: '/auth/login', query: {} });
  expect(autoHeld()).toBe(true);
});

// 绑定还在，飞书里可以马上再登录，所以不拦自动登录。
it('改好密码后退出本地登录，不拦飞书自动登录', async () => {
  signedIn('mine');
  nav.currentRoute.value = { fullPath: '/app/password', path: '/app/password' };
  await useAuthStore().leaveRevoked();
  expect(api.logout).not.toHaveBeenCalled();
  expect(useAccessStore().accessToken).toBeNull();
  expect(nav.replace).toHaveBeenCalledWith({ path: '/auth/login', query: {} });
  expect(autoHeld()).toBe(false);
});

it('访问令牌快到期时先续期，让服务器认得出是本人', async () => {
  const other = signedIn('mine', 1000);
  api.renew.mockResolvedValue(tokens('next'));
  await useAuthStore().renewIfStale();
  expect(useAccessStore().accessToken).toBe('token-next');
  // 其他标签页只需要换用新令牌，不会被退出。
  expect(other.changed()).toBe('refresh');
});

it('令牌还有效或没有登录时不续期；续期失败不退出', async () => {
  await useAuthStore().renewIfStale();
  signedIn('mine');
  await useAuthStore().renewIfStale();
  expect(api.renew).not.toHaveBeenCalled();
  signedIn('mine', 1000);
  api.renew.mockRejectedValue(new Error('offline'));
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  // 连不上时保留原状，由后面的登录结果决定。
  await useAuthStore().renewIfStale();
  expect(useAccessStore().accessToken).toBe('token-mine');
  log.mockRestore();
});

it('口令登录受限时写明等多久', async () => {
  api.login.mockRejectedValue({
    code: 429,
    message: '登录太频繁，请稍后再试',
    // 服务器给的等待秒数。
    reason: 'LOGIN_TOO_FREQUENT',
    retryAfter: '120',
  });
  await useAuthStore().authLogin({ password: 'typed', username: 'sample' });
  const shown = api.notify.error.mock.calls[0]?.[0].description;
  expect(shown).toContain('feishu.minutes');
});
