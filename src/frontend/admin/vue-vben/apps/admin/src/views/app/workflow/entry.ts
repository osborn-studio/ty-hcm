// 组织变更单在哪一页办，别的页面要给链接时从这里取。只看后端下发了哪些页面，不按角色猜。
import type { Router } from 'vue-router';

export const orgDesk = 'OrganizationDesk'; // 组织待办的页面名称

/**
 * 组织变更的去处。两样都管的人有单独一页；只管组织的人就是工作台。
 * 工作台已经换成人事清单又没有单独一页时，没有去处。
 */
export function orgDeskRoute(
  router?: Pick<Router, 'getRoutes' | 'hasRoute'>,
): string | undefined {
  if (router?.hasRoute(orgDesk)) return orgDesk;
  const home = router?.getRoutes().find((row) => row.name === 'WorkspaceHome');
  return home?.children.length === 0 ? 'WorkspaceHome' : undefined;
}
