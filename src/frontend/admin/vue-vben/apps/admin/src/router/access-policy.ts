// 仅接受服务端授权的菜单项，失败交给路由层处理。
import type { RouteRecordStringComponent } from '@vben/types';

import { filterRoster } from '../views/app/personnel/roster-access';

/** 读取可访问路由。请求失败与当前无权限分别处理。 */
export async function loadGrantedRoutes(
  fetchMenu: () => Promise<unknown>,
): Promise<RouteRecordStringComponent[]> {
  // 兼容统一客户端已经解包和原始响应两种形式。
  const response = await fetchMenu();
  if (!response || typeof response !== 'object') return [];
  const body = 'data' in response ? response.data : response;
  // 不回退到本地静态权限路由。
  if (!body || typeof body !== 'object' || !('items' in body)) return [];
  return Array.isArray(body.items) ? filterRoster(body.items) : [];
}

/** 角色只标识成员身份，功能指令只读取服务端的权限码集合。 */
export function permissionCodes(grant: { codes?: string[] }): string[] {
  return grant.codes ?? [];
}

// 只核对登录身份的本人页面，顺序与服务端下发的菜单一致。
const selfMenus: Record<string, string> = {
  MyEntry: '/app/my-entry',
  MyProfile: '/app/my-profile',
};
export const selfPages = Object.values(selfMenus);

/** 专用会话只含本人入口，由服务端菜单确定。在职人员兼有其他入口时仍按普通成员登录。 */
export function entryHome(routes: RouteRecordStringComponent[]) {
  const root = routes[0];
  const children = root?.children ?? [];
  const first = children[0];
  if (
    routes.length !== 1 ||
    root?.name !== 'EntryHome' ||
    root.path !== '/app' ||
    !first ||
    root.redirect !== first.path
  )
    return;
  // 名称和地址必须逐一对应，且不能重复。
  const known = children.every(
    (row) => selfMenus[String(row.name)] === row.path,
  );
  const unique = new Set(children.map((row) => row.path)).size;
  if (known && unique === children.length) return first.path;
}

/** 专用会话打开其他地址时回到第一个已下发的本人页面。 */
export function entryTarget(path: string, granted: string[]) {
  return granted.includes(path) ? path : (granted[0] ?? '/app/my-entry');
}
