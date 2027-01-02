// 今日和更多是汇总页，只引用本人已有的页面，不增加任何权限。
import type { RouteRecordStringComponent } from '@vben/types';

import { deskPage, morePage, todayPage } from '#/layouts/shell/nav';

/** 汇总页和后端页面同级，仍由菜单生成路由。名称用词条，换语言时跟着变。 */
function shellPage(
  name: string,
  path: string,
  component: string,
  title = `osShell.nav.${name.toLowerCase()}`,
) {
  return {
    component,
    meta: { title },
    name,
    path,
  } satisfies RouteRecordStringComponent;
}

// 授权范围原来在工作台，工作台转到今日以后单独成页，自动列在更多里。
const scopes = shellPage(
  'MyScopes',
  '/app/my-scopes',
  '/app/my-scopes/index',
  'osShell.pages.scopes',
);

/** 工作台下面分了页的人有人事待办，另设今日，原来的工作台地址也转到今日。 */
function withToday(children: RouteRecordStringComponent[]) {
  const split = children.some(
    (row) => row.path === deskPage && row.children?.length,
  );
  if (!split) return children;
  return [
    shellPage('Today', todayPage, '/app/workbench/today/index'),
    ...children.map((row) =>
      row.path === deskPage ? { ...row, redirect: todayPage } : row,
    ),
    scopes,
  ];
}

/** 有工作台的人才加汇总页。待选账套和只有本人入职时原样返回。 */
export function withShellPages(
  routes: RouteRecordStringComponent[],
): RouteRecordStringComponent[] {
  const [root, ...rest] = routes;
  const children = root?.children ?? [];
  const desk = children.some((row) => row.path === deskPage);
  if (!root || !desk || root.redirect === '/app/books') return routes;
  const more = shellPage('More', morePage, '/app/more/index');
  return [{ ...root, children: [...withToday(children), more] }, ...rest];
}
