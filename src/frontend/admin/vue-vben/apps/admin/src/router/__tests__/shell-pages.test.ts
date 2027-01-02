// 今日和更多只汇总本人已有的页面，不替任何人增加权限。
import type { RouteRecordStringComponent } from '@vben/types';

import { expect, it } from 'vitest';

import { morePages, navAreas } from '#/layouts/shell/nav';

import { withShellPages } from '../shell-pages';

// 后端菜单的最小样子。
function page(path: string, rest = {}): RouteRecordStringComponent {
  return { component: '', meta: { title: path }, name: path, path, ...rest };
}
const pending = page('/app/workbench/pending');
const desk = page('/app/workbench', { children: [pending] });
const root = (children: RouteRecordStringComponent[], rest = {}) => [
  page('/app', { children, redirect: children[0]?.path, ...rest }),
];
const paths = (routes: RouteRecordStringComponent[]) =>
  routes[0]?.children?.map((row) => row.path);

it('有人事待办的人加今日、我的授权范围和更多，原有页面不动', () => {
  const routes = withShellPages(root([desk]));
  expect(paths(routes)).toEqual([
    '/app/today',
    '/app/workbench',
    '/app/my-scopes',
    '/app/more',
  ]);
  // 名称用词条，换语言时跟着变。
  expect(routes[0]?.children?.[2]).toEqual({
    component: '/app/my-scopes/index',
    meta: { title: 'osShell.pages.scopes' },
    name: 'MyScopes',
    path: '/app/my-scopes',
  });
});

it('我的授权范围放在更多里，不占底栏', () => {
  const allowed = [
    '/app/today',
    pending.path,
    '/app/personnel',
    '/app/personnel/entry',
    '/app/my-scopes',
    '/app/more',
  ];
  expect(navAreas(allowed).flatMap((area) => area.pages)).not.toContain(
    '/app/my-scopes',
  );
  expect(morePages(allowed)).toEqual(['/app/my-scopes']);
});

it('原来的工作台地址和登录落点都转到今日', () => {
  const routes = withShellPages(root([{ ...desk, redirect: pending.path }]));
  const bench = routes[0]?.children?.[1];
  expect(bench).toMatchObject({
    path: '/app/workbench',
    redirect: '/app/today',
  });
  expect(bench?.children).toEqual([pending]);
});

it('没有人事待办的人沿用工作台，只加更多', () => {
  const routes = withShellPages(root([page('/app/workbench')]));
  expect(paths(routes)).toEqual(['/app/workbench', '/app/more']);
  expect(routes[0]?.redirect).toBe('/app/workbench');
});

it.each([
  ['待选账套', root([page('/app/books')], { redirect: '/app/books' })],
  ['只有账套页', root([page('/app/books')])],
  ['只有本人入职', root([page('/app/my-entry')])],
  ['没有菜单', []],
])('%s时不加任何页面', (_name, routes) => {
  expect(withShellPages(routes)).toEqual(routes);
});
