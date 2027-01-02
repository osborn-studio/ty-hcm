// 从命令行和 AI 工具给的网址进来：短码允许页、「AI 工具」页、带编号的待办。
// 用真实路由和守卫走一遍，别的页面不能跟着放开。
import type { RouteRecordRaw } from 'vue-router';

import { createMemoryHistory, createRouter } from 'vue-router';

import { useAccessStore, useUserStore } from '@vben/stores';

import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, expect, it, vi } from 'vitest';

// 被测的守卫、路由和暂存。
import { holdVisit, takeVisit, visitWaiting } from '#/stores/agent/visit';
import { takeCase } from '#/stores/linked-case';

import { bookRoute } from '../book-route';
import { createRouterGuard } from '../guard';
import { agentRoutes } from '../routes/agent';

type Router = ReturnType<typeof createRouter>;
// 服务器给的权限码和菜单，由用例改。
const server = vi.hoisted(() => ({
  codes: [] as string[],
  home: '/app/workbench' as null | string,
  menus: [] as { name: string; path: string }[],
}));
const blank = vi.hoisted(() => ({ template: '<i />' }));
vi.mock('#/layouts', () => ({ AuthPageLayout: blank, BasicLayout: blank }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/views/_core/authentication/login.vue', () => ({ default: blank }));
vi.mock('#/views/app/agent/login.vue', () => ({ default: blank }));
vi.mock('#/views/app/agent/tools.vue', () => ({ default: blank }));
vi.mock('#/views/app/password/index.vue', () => ({ default: blank }));
// 登录仓库只提供守卫要用的读取。
vi.mock('#/stores', () => ({
  useAuthStore: () => ({
    getUserPermissionCodes: async () => {
      // 专用账号没有成员资料。
      useUserStore().setUserInfo(
        server.home ? ({ homePath: server.home, id: 7 } as never) : null,
      );
      useAccessStore().setAccessCodes(server.codes);
      return server.codes;
    },
  }),
}));
// 菜单按用例给的生成真实路由，没有给的页面就不存在。
vi.mock('../access', () => ({
  generateAccess: async ({ router }: { router: Router }) => {
    for (const row of server.menus)
      router.addRoute({ ...row, component: blank } as RouteRecordRaw);
    return { accessibleMenus: server.menus, accessibleRoutes: server.menus };
  },
}));

const pending = ['hcm:books:enabled', 'hcm:books:required']; // 有账套但没有选
const todo = '/app/workbench/pending'; // 我的待办
const done = '/app/workbench/handled'; // 我已办理
let router: Router;

beforeEach(async () => {
  takeVisit();
  takeCase();
  setActivePinia(createPinia());
  Object.assign(server, { codes: [], home: '/app/workbench', menus: [] });
  const { routes } = await import('../routes');
  router = createRouter({ history: createMemoryHistory(), routes });
  createRouterGuard(router);
});

/** 打开一个地址，返回最后停在哪里。 */
async function open(path: string) {
  await router.push(path);
  return router.currentRoute.value.fullPath;
}
/** 登录成功，仓库里有令牌。 */
function signIn() {
  useAccessStore().setAccessToken('token-a');
}

it('没登录时先去登录，短码不进登录页的地址', async () => {
  const at = await open('/agent-login?code=BCDF-GHJL');
  expect(at).toMatch(/^\/auth\/login/);
  expect(at).not.toContain('BCDF');
  expect(visitWaiting()).toBe(true);
});

// 登录后各种方式都先进服务器给的首页，由守卫带回来。
it('登录后不论先进哪一页，都回到允许页，短码还在', async () => {
  server.menus = [{ name: 'Workbench', path: '/app/workbench' }];
  await open('/agent-login?code=BCDF-GHJL');
  signIn();
  expect(await open('/app/workbench')).toBe('/agent-login');
  expect(takeVisit()).toBe('BCDF-GHJL');
  // 取走以后不再拦，别的页面照常打开。
  expect(await open('/app/workbench')).toBe('/app/workbench');
});

it('已登录时直接打开，地址里的短码马上去掉', async () => {
  signIn();
  expect(await open('/agent-login?code=BCDF-GHJL')).toBe('/agent-login');
  // 页面开着时又粘贴了一个新网址。
  takeVisit();
  expect(await open('/agent-login/?code=CCCC-CCCC&next=/x')).toBe(
    '/agent-login',
  );
  expect(takeVisit()).toBe('CCCC-CCCC');
});

it('入职专用账号能打开两个页面，别的地址仍回到本人入口', async () => {
  server.home = null;
  server.menus = [{ name: 'MyEntry', path: '/app/my-entry' }];
  // 没有短码要处理时，按打开的地址决定。
  signIn();
  expect(await open('/app/ai-tools')).toBe('/app/ai-tools');
  expect(await open('/agent-login')).toBe('/agent-login');
  useAccessStore().setIsAccessChecked(false);
  expect(await open('/app/personnel')).toBe('/app/my-entry');
});

// 入职专用号的首页不是工作台，也要能回到允许页。
it('入职专用账号从短码网址来，登录后回到允许页', async () => {
  server.home = null;
  server.menus = [{ name: 'MyEntry', path: '/app/my-entry' }];
  await open('/agent-login?code=BCDF-GHJL');
  signIn();
  expect(await open('/app/my-entry')).toBe('/agent-login');
});

// 没选账套时只多放行这两个页面。
it('没有选账套的人能打开两个页面，别的页面仍要先选账套', async () => {
  server.codes = pending;
  server.home = '/app/books';
  server.menus = [
    { name: 'Books', path: '/app/books' },
    { name: 'Personnel', path: '/app/personnel' },
  ];
  signIn();
  expect(await open('/agent-login?code=BCDF-GHJL')).toBe('/agent-login');
  takeVisit();
  expect(await open('/app/ai-tools')).toBe('/app/ai-tools');
  expect(await open('/app/personnel')).toBe('/app/books');
});

// 只认完整地址，名称相近的不放行。
it('放行的只有这三个地址', () => {
  const home = '/app/books';
  for (const path of ['/agent-login', '/app/ai-tools', '/app/password'])
    expect(bookRoute(path, pending, home)).toBeUndefined();
  // 相近的和下级的地址都不算。
  for (const path of [
    '/agent',
    '/agent-login-other',
    '/agent-login/x',
    '/app/ai-tools-other',
    '/app/ai-tools/x',
    '/app/password/x',
    '/app/personnel',
    '/app/workbench',
  ])
    expect(bookRoute(path, pending, home)).toBe(home);
});

// 在登录页放着不管，后来登录的可能是别人。
it('短码过期后登录，按原来的规则进首页', async () => {
  vi.useFakeTimers();
  server.menus = [{ name: 'Workbench', path: '/app/workbench' }];
  holdVisit('BCDF-GHJL');
  vi.advanceTimersByTime(600_000);
  signIn();
  expect(await open('/app/workbench')).toBe('/app/workbench');
  vi.useRealTimers();
});

// 入口只有短码网址和头像菜单。
it('两个页面不进菜单，允许页不留页签', () => {
  const [root] = agentRoutes;
  expect(root?.meta?.hideInMenu).toBe(true);
  const login = root?.children?.find(({ path }) => path === '/agent-login');
  expect(login?.meta?.hideInTab).toBe(true);
  // 不缓存，离开后选过的内容不留。
  for (const page of root?.children ?? [])
    expect(page.meta?.keepAlive).toBeFalsy();
});

/** 菜单里有待办、已办理和选账套三页。 */
function workbench() {
  server.home = '/app/books';
  server.menus = [todo, done, '/app/books'].map((path) => ({
    name: path,
    path,
  }));
}

// 编号留在地址里，刷新会再弹一次。
it('打开待办时取走编号，地址换成干净的，只能取一次', async () => {
  workbench();
  signIn();
  expect(await open(`${todo}?caseId=0007`)).toBe(todo);
  expect(takeCase()).toBe('0007');
  expect(takeCase()).toBeUndefined();
});

// 点开网址时可能还没登录。
it('没登录时编号跟着原来的回跳地址，登录后再取走', async () => {
  workbench();
  const login = await open(`${todo}?caseId=0007`);
  expect(login).toMatch(/^\/auth\/login/);
  expect(takeCase()).toBeUndefined();
  signIn();
  // 登录后先去首页，守卫再带回原来要去的地址。
  expect(await open('/app/books')).toBe(todo);
  expect(takeCase()).toBe('0007');
});

// 返回键回到的是换过的地址。
it('返回时地址里没有编号，不会再取到', async () => {
  workbench();
  signIn();
  await open(`${todo}?caseId=0007`);
  takeCase();
  await open(done);
  router.back();
  await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toBe(todo));
  expect(takeCase()).toBeUndefined();
});

// 没有选账套的人照旧先去选，不因为带了编号就放行。
it('没有选账套时仍转去选账套，编号不留下', async () => {
  workbench();
  server.codes = pending;
  signIn();
  expect(await open(`${todo}?caseId=0007`)).toBe('/app/books');
  expect(takeCase()).toBeUndefined();
});

// 原有的链接写法不能变。
it('卡住的单据和别的页面照原样处理', async () => {
  workbench();
  signIn();
  for (const path of [
    `${todo}?tab=blocked&caseId=0007`,
    `${done}?caseId=0007`,
    `${todo}?tab=x`,
  ]) {
    expect(await open(path)).toBe(path);
    expect(takeCase()).toBeUndefined();
  }
});

// 空的或重复的参数不当作编号，但地址同样要干净。
it('编号为空时只打开列表，重复时取第一个', async () => {
  workbench();
  signIn();
  expect(await open(`${todo}?caseId=`)).toBe(todo);
  expect(takeCase()).toBeUndefined();
  await open(done);
  await open(`${todo}?caseId=1&caseId=2`);
  expect(takeCase()).toBe('1');
});

// 改密码同样只看登录身份，谁都能改自己的。
it.each([
  ['入职专用账号', null, [] as string[], '/app/my-entry'],
  ['没有选账套的人', '/app/books', pending, '/app/books'],
])('%s能打开改密码页', async (_, home, codes, first) => {
  Object.assign(server, { codes, home });
  server.menus = [{ name: 'First', path: first }];
  signIn();
  expect(await open('/app/password')).toBe('/app/password');
});

it('没登录时不能打开改密码页，登录后回到这一页', async () => {
  const at = await open('/app/password');
  expect(at).toMatch(/^\/auth\/login/);
  expect(decodeURIComponent(decodeURIComponent(at))).toContain('/app/password');
});
