// 更多是汇总页，只引用本人已有的页面，不增加任何权限。
import type { RouteRecordStringComponent } from '@vben/types';

import { deskPage, morePage } from '#/layouts/shell/nav';

/** 汇总页和后端页面同级，仍由菜单生成路由。名称用词条，换语言时跟着变。 */
function shellPage(name: string, path: string, component: string) {
  return {
    component,
    meta: { title: `osShell.nav.${name.toLowerCase()}` },
    name,
    path,
  } satisfies RouteRecordStringComponent;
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
  return [{ ...root, children: [...children, more] }, ...rest];
}
