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
