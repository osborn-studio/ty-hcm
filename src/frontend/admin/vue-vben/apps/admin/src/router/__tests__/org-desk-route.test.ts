// 组织变更单的链接用真实路由和守卫走一遍：单据号只用一次，没有页面的人和打开陌生网址一样。
import type { RouteRecordRaw } from 'vue-router';

import { createMemoryHistory, createRouter } from 'vue-router';

import { useAccessStore, useUserStore } from '@vben/stores';

import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, expect, it, vi } from 'vitest';

import { takeCase } from '#/stores/linked-case';
import { orgDeskRoute } from '#/views/app/workflow/entry';

import { createRouterGuard } from '../guard';

type Router = ReturnType<typeof createRouter>;
const server = vi.hoisted(() => ({ menus: [] as any[] })); // 后端下发的菜单
const blank = vi.hoisted(() => ({ template: '<i />' }));
vi.mock('#/layouts', () => ({ AuthPageLayout: blank, BasicLayout: blank }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/views/_core/authentication/login.vue', () => ({ default: blank }));
vi.mock('#/views/_core/fallback/not-found.vue', () => ({ default: blank }));
vi.mock('#/views/app/agent/login.vue', () => ({ default: blank }));
vi.mock('#/views/app/agent/tools.vue', () => ({ default: blank }));
vi.mock('#/stores', () => ({
  useAuthStore: () => ({
    getUserPermissionCodes: async () => {
      useUserStore().setUserInfo({
        homePath: '/app/workbench',
        id: 7,
      } as never);
      return [];
    },
  }),
}));
// 菜单按用例给的生成真实路由，没有给的页面就不存在。
vi.mock('../access', () => ({
  generateAccess: async ({ router }: { router: Router }) => {
    for (const row of server.menus) router.addRoute(row as RouteRecordRaw);
    return { accessibleMenus: server.menus, accessibleRoutes: server.menus };
  },
}));

const desk = '/app/opm/org_desk'; // 组织待办
const home = '/app/workbench'; // 工作台
const pending = `${home}/pending`; // 人事的我的待办
const page = (name: string, path: string) => ({ component: blank, name, path });
const split = {
  children: [page('PersonnelPending', pending)],
  name: 'WorkspaceHome',
  path: home,
  redirect: '/app/today',
};
let router: Router;

beforeEach(async () => {
  takeCase();
  takeCase('org');
  setActivePinia(createPinia());
  const { routes } = await import('../routes');
  router = createRouter({ history: createMemoryHistory(), routes });
  createRouterGuard(router);
  useAccessStore().setAccessToken('synthetic');
});

/** 打开一个地址，返回最后停在哪里。 */
async function open(path: string) {
  await router.push(path);
  return router.currentRoute.value.fullPath;
}

it('两样都管的人从链接进组织待办，单据号用一次就没有了', async () => {
  server.menus = [
    page('Today', '/app/today'),
    split,
    page('OrganizationDesk', desk),
  ];
  await open('/app/today');
  const name = orgDeskRoute(router);
  expect(name).toBe('OrganizationDesk');
  await router.push({ name, query: { caseId: '7' } });
  expect(router.currentRoute.value.fullPath).toBe(desk);
  // 人事的我的待办拿不到这个号，不会拿它去查人事单据。
  expect(takeCase()).toBeUndefined();
  expect(takeCase('org')).toBe('7');
  expect(takeCase('org')).toBeUndefined();
});

it('只管组织的人从链接进工作台，同样只打开一次', async () => {
  server.menus = [page('WorkspaceHome', home)];
  await open(home);
  const name = orgDeskRoute(router);
  expect(name).toBe('WorkspaceHome');
  await router.push({ name, query: { caseId: '7' } });
  expect(router.currentRoute.value.fullPath).toBe(home);
  expect(takeCase('org')).toBe('7');
});

it('没有组织待办的人没有去处，不把人带到人事待办', async () => {
  server.menus = [page('Today', '/app/today'), split];
  await open('/app/today');
  expect(orgDeskRoute(router)).toBeUndefined();
});

it('没有这一页的人直接输网址，和陌生网址一样处理', async () => {
  server.menus = [page('Today', '/app/today'), split];
  await open('/app/today');
  for (const path of [`${desk}?caseId=7`, '/app/opm/no_such_page?caseId=7']) {
    expect(await open(path)).toBe(path);
    expect(router.currentRoute.value.name).toBe('FallbackNotFound');
    expect(takeCase('org')).toBeUndefined();
  }
});

it('人事单据号不会带到组织待办', async () => {
  server.menus = [
    page('PersonnelPending', pending),
    page('OrganizationDesk', desk),
  ];
  await open(`${pending}?caseId=9`);
  expect(takeCase('org')).toBeUndefined();
  expect(takeCase()).toBe('9');
});
