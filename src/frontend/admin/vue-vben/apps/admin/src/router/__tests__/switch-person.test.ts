// 同一窗口换人登录。登录仓库、路由、守卫和菜单生成都用真实代码，只替换接口、外框和页面。
import type { RouteRecordStringComponent } from '@vben/types';

import { createApp } from 'vue';

import { initStores, useAccessStore } from '@vben/stores';

import { setActivePinia } from 'pinia';
import { beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

// 接口按当前登录的人返回菜单和首页。
const api = vi.hoisted(() => ({
  me: vi.fn(), // 本人资料
  owner: vi.fn(), // 令牌是谁的
  routes: vi.fn(), // 菜单
  tokens: vi.fn(), // 登录
}));
const blank = vi.hoisted(() => ({ default: { template: '<i />' } }));
vi.mock('#/api', () => ({ fetchNavigation: api.routes }));
vi.mock('#/api/composables', () => ({
  // 每个成员都有这个码，旧首页地址凭它转到工作台。
  fetchMyPermissionCode: async () => ({ codes: ['hcm:directory:workspace'] }),
  fetchNavigation: api.routes,
  fetchUserProfile: api.me,
  loginMutation: { execute: api.tokens },
  logoutMutation: { execute: async () => ({}) },
  refreshTokenMutation: { execute: vi.fn() },
}));
// 飞书换人时会先查旧登录是谁，再退出旧登录。
vi.mock('#/api/composables/feishu', () => ({
  revokeSession: async () => ({}),
  sessionOwner: api.owner,
}));
vi.mock('#/plugins/vue-query', () => ({ queryClient: { clear: vi.fn() } }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({
  notification: { error: vi.fn(), success: vi.fn() },
}));
vi.mock('#/stores/password', () => ({ encryptPassword: () => 'cipher' }));
vi.mock('#/stores/personnel-session', () => ({ bindPersonnelSession() {} }));
// 外框和页面只占位，只看路由停在哪一页。
vi.mock('#/layouts', () => ({
  AuthPageLayout: blank.default,
  BasicLayout: blank.default,
}));
vi.mock('#/views/_core/authentication/login.vue', () => blank);
vi.mock('#/views/_core/authentication/feishu-entry.vue', () => blank);
vi.mock('#/views/_core/fallback/not-found.vue', () => blank);
vi.mock('#/views/app/workbench/index.vue', () => blank);
vi.mock('#/views/app/workbench/today/index.vue', () => blank);
vi.mock('#/views/app/personnel-move/index.vue', () => blank);
vi.mock('#/views/app/my-scopes/index.vue', () => blank);
vi.mock('#/views/app/more/index.vue', () => blank);
vi.mock('#/views/app/my-profile/index.vue', () => blank);

const MISSING = 'FallbackNotFound'; // 找不到页面
const MOVE = '/app/personnel/move'; // 员工异动

/** 后端菜单的一项。 */
function page(name: string, path: string, rest = {}) {
  const meta = { title: name };
  return { component: `${path}/index`, meta, name, path, ...rest };
}

/** 有人事待办的人：工作台分页，另有员工异动。 */
function manager(): RouteRecordStringComponent[] {
  const desk = page('WorkspaceHome', '/app/workbench', {
    children: [page('PersonnelPending', '/app/workbench/pending')],
    component: '',
  });
  const children = [desk, page('PersonnelMove', MOVE)];
  return [page('Home', '/app', { children, component: 'BasicLayout' })];
}

/** 普通员工：工作台没有分页，另有我的资料。 */
function employee(): RouteRecordStringComponent[] {
  const desk = page('WorkspaceHome', '/app/workbench');
  const children = [desk, page('MyProfile', '/app/my-profile')];
  return [page('Home', '/app', { children, component: 'BasicLayout' })];
}

// 登录前先定好这个人的菜单和首页，令牌每次不同。
let turn = 0;
function become(menu: () => RouteRecordStringComponent[], homePath: string) {
  turn += 1;
  const tokens = { access_token: `token-${turn}`, expires_in: '900' };
  api.routes.mockImplementation(async () => ({ items: menu() }));
  api.me.mockResolvedValue({ homePath, id: turn });
  api.tokens.mockResolvedValue(tokens);
  return tokens;
}
/** 下一个登录的是有人事待办的人。 */
const asManager = () => become(manager, '/app/workbench');
/** 下一个登录的是普通员工。 */
const asEmployee = () => become(employee, '/app/my-profile');

/** 取同一个窗口里的路由和登录仓库。 */
async function tab() {
  const { router } = await import('#/router');
  const { useAuthStore } = await import('#/stores');
  const auth = useAuthStore();
  const login = () => auth.authLogin({ password: 'typed', username: 'sample' });
  return { auth, login, router };
}

// 每条从登录页开始，没有人登录。
beforeEach(async () => {
  localStorage.clear();
  bookEpoch.sync();
  // 和正式启动一样安装仓库，退出时才会真的清空。
  setActivePinia(await initStores(createApp({}), { namespace: 'switch' }));
  api.owner.mockResolvedValue(undefined);
  const { resetRoutes, router } = await import('#/router');
  resetRoutes();
  await router.push('/auth/login');
});

it('退出后换人登录，菜单和网址都能打开', async () => {
  const { auth, login, router } = await tab();
  asManager();
  await login();
  expect(router.currentRoute.value.path).toBe('/app/today');
  await auth.logout(false);
  // 第二个人也有人事待办，页面和第一个人一样多。
  asManager();
  await login();
  expect(router.currentRoute.value.path).toBe('/app/today');
  expect(useAccessStore().accessMenus).not.toEqual([]);
  for (const path of [MOVE, '/app/my-scopes', '/app/more']) {
    await router.push(path);
    expect(router.currentRoute.value.name).not.toBe(MISSING);
  }
});

it('登录失效后再次登录，回到原来的页面', async () => {
  const { auth, login, router } = await tab();
  asManager();
  await login();
  await router.push(MOVE);
  await auth.reauthenticate();
  // 登录页带着刚才的地址。
  expect(router.currentRoute.value.query.redirect).toBeTruthy();
  asManager();
  await login();
  expect(router.currentRoute.value.name).toBe('PersonnelMove');
});

it('在飞书里换身份后，页面照常打开', async () => {
  const { auth, login, router } = await tab();
  asManager();
  await login();
  await router.push('/auth/feishu');
  // 飞书确认的是另一个人，先清掉旧登录再进入。
  await auth.enterFeishu(asManager(), { target: MOVE });
  expect(router.currentRoute.value.name).toBe('PersonnelMove');
});

it('换成普通员工后，上一人的页面打不开，自己的页面能打开', async () => {
  const { auth, login, router } = await tab();
  asManager();
  await login();
  await auth.logout(false);
  asEmployee();
  await login();
  expect(router.currentRoute.value.path).toBe('/app/my-profile');
  // 没有权限的地址和不存在的地址一样，不说明有这个页面。
  await router.push(MOVE);
  expect(router.currentRoute.value.name).toBe(MISSING);
  await router.push('/app/my-profile');
  expect(router.currentRoute.value.name).toBe('MyProfile');
});

it('带着上一人的地址登录，没有权限时不露出内容，返回首页能继续用', async () => {
  const { auth, login, router } = await tab();
  asManager();
  await login();
  await router.push(MOVE);
  await auth.reauthenticate();
  asEmployee();
  await login();
  // 沿用原来的规则：打不开的地址显示找不到页面。
  expect(router.currentRoute.value.path).toBe(MOVE);
  expect(router.currentRoute.value.name).toBe(MISSING);
  // 页面上的「返回首页」打开根地址。
  await router.push('/');
  expect(router.currentRoute.value.name).toBe('WorkspaceHome');
});
