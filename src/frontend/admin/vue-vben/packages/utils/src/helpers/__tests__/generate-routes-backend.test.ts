// 后端菜单转成路由时，不能改动传进来的菜单。
import type {
  ComponentRecordType,
  RouteRecordStringComponent,
} from '@vben-core/typings';

import { expect, it } from 'vitest';

import { generateRoutesByBackend } from '../generate-routes-backend';

// 外框和页面只要能认出是哪一个。
const layout = async () => 'layout';
const move = async () => 'move';
const pageMap: ComponentRecordType = { '../views/app/move/index.vue': move };

/** 一级外框下面一个页面。 */
function menu(): RouteRecordStringComponent[] {
  const page = {
    component: '/app/move/index',
    meta: { title: '员工异动' },
    name: 'Move',
    path: '/app/move',
  };
  return [
    {
      children: [page],
      component: 'BasicLayout',
      meta: { title: '首页' },
      name: 'Home',
      path: '/app',
    },
  ];
}

/** 按给定的菜单生成路由。 */
function build(routes: RouteRecordStringComponent[]) {
  return generateRoutesByBackend({
    fetchMenuListAsync: async () => routes,
    layoutMap: { BasicLayout: layout },
    pageMap,
  } as never);
}

it('转换后原来的菜单不变', async () => {
  const routes = menu();
  await build(routes);
  expect(routes).toEqual(menu());
});

it('同一份菜单可以反复转换，每次都能得到页面', async () => {
  const routes = menu();
  // 同一窗口退出再登录，会用同一份页面定义再转换一次。
  await build(routes);
  const [home] = await build(routes);
  expect(home?.component).toBe(layout);
  expect(home?.children?.[0]?.component).toBe(move);
});
