// 飞书手机里先到哪一页：经理先到今日，普通员工有待入职单先到我的入职，没有就到我的资料。
import type { RouteRecordRaw } from 'vue-router';

import { createMemoryHistory, createRouter } from 'vue-router';

import { DEFAULT_HOME_PATH } from '@vben/constants';
import { useAccessStore, useUserStore } from '@vben/stores';

import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, expect, it, vi } from 'vitest';

import { createRouterGuard } from '../guard';

// 服务器给的首页和菜单，以及是不是在飞书手机里，由用例改。
const server = vi.hoisted(() => ({
  codes: [] as string[],
  home: '',
  inside: true,
  pages: [] as string[],
}));
const blank = vi.hoisted(() => ({ template: '<i />' }));
vi.mock('#/layouts', () => ({ AuthPageLayout: blank, BasicLayout: blank }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/views/_core/authentication/login.vue', () => ({ default: blank }));
vi.mock('#/stores/feishu/phone', () => ({
  isFeishuPhone: () => server.inside,
}));
// 登录仓库只提供守卫要用的读取。
vi.mock('#/stores', () => ({
  useAuthStore: () => ({
    getUserPermissionCodes: async () => {
      useUserStore().setUserInfo({ homePath: server.home, id: 7 } as never);
      useAccessStore().setAccessCodes(server.codes);
      return server.codes;
    },
  }),
}));
// 菜单按用例给的生成真实路由。
vi.mock('../access', () => ({
  generateAccess: async ({ router }: { router: unknown }) => {
    const menus = server.pages.map((path) => ({ name: path, path }));
    for (const row of menus)
      (router as ReturnType<typeof createRouter>).addRoute({
        ...row,
        component: blank,
      } as RouteRecordRaw);
    return { accessibleMenus: menus, accessibleRoutes: menus };
  },
}));

const mine = ['/app/my-entry', '/app/my-profile']; // 本人的两页
const desk = ['/app/workbench', '/app/personnel', '/app/more'];
const orgs = '/app/opm/org_unit'; // 组织管理

// 每条都从刚打开、已经登录开始。
beforeEach(() => {
  setActivePinia(createPinia());
  useAccessStore().setAccessToken('token-a');
  Object.assign(server, { codes: [], home: '', inside: true, pages: [] });
});

/** 打开一个地址，返回最后停在哪里。 */
async function open(path: string) {
  const { routes } = await import('../routes');
  const router = createRouter({ history: createMemoryHistory(), routes });
  createRouterGuard(router);
  await router.push(path);
  return router.currentRoute.value.path;
}

it.each([
  ['有待入职单的员工', mine, '/app/my-profile', '/app/my-entry'],
  ['普通员工', mine.slice(1), '/app/my-profile', '/app/my-profile'],
  ['店长', [...desk, '/app/my-profile'], '/app/workbench', '/app/workbench'],
  ['经理', ['/app/today', ...desk, ...mine], '/app/personnel', '/app/today'],
  // 只管平台的人没有人事待办，和口令登录落在同一页。
  ['平台管理员', [...desk, orgs], orgs, orgs],
])('%s先到该去的那一页', async (_, pages, home, expected) => {
  Object.assign(server, { home, pages });
  expect(await open(DEFAULT_HOME_PATH)).toBe(expected);
  // 以后回首页也是同一页。
  expect(useUserStore().userInfo?.homePath).toBe(expected);
});

it('打开的是具体页面时照常打开，刷新也留在原页', async () => {
  Object.assign(server, { home: '/app/my-profile', pages: mine });
  expect(await open('/app/my-profile')).toBe('/app/my-profile');
});

it('还没选账套的人仍先去选账套', async () => {
  Object.assign(server, {
    codes: ['hcm:books:enabled', 'hcm:books:required'],
    home: '/app/books',
    pages: ['/app/books', '/app/my-profile'],
  });
  expect(await open(DEFAULT_HOME_PATH)).toBe('/app/books');
});

it('电脑和普通浏览器仍用服务器给的首页', async () => {
  Object.assign(server, {
    home: '/app/my-profile',
    inside: false,
    pages: mine,
  });
  expect(await open(DEFAULT_HOME_PATH)).toBe('/app/my-profile');
});
