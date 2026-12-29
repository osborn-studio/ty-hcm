// 只消费后端已授予的导航。此处不添加菜单或功能权限。
import type { RouteRecordStringComponent } from '@vben/types';

export const rosterPath = '/app/personnel';
export const detailPath = `${rosterPath}/detail/:ref`;

// 同时兼容导航原件和 Vben 转换后的动态路由。
interface Route {
  component?: unknown; // 原始页面组件
  path?: string; // 服务端路径
  children?: readonly Route[]; // 下级菜单
  redirect?: unknown; // 待选账重定向
  meta?: { hideInMenu?: boolean }; // 服务端可见性
}

// 递归寻找所有业务入口，防止混入重复定义。
function collect(routes: readonly Route[]): Route[] {
  return routes.flatMap((row) => [row, ...collect(row.children ?? [])]);
}

// 新菜单的详情在抽屉内，旧菜单仍要求完整的入口对。
function grouped(rows: readonly Route[]) {
  return rows.some(
    (row) =>
      row.path === '/app/relations' &&
      row.children?.some((child) => child.path === rosterPath),
  );
}

// 不从缺失的路径推断名册访问资格。
export function hasRosterRoutes(routes: readonly Route[]) {
  const all = collect(routes);
  if (all.some((row) => row.redirect === '/app/books')) return false;
  const entries = all.filter((row) => row.path === rosterPath);
  const details = all.filter((row) => row.path === detailPath);
  return (
    entries.length === 1 &&
    !entries[0]?.meta?.hideInMenu &&
    (grouped(all)
      ? details.length === 0
      : details.length === 1 && details[0]?.meta?.hideInMenu === true)
  );
}

// 缺少入口依据时移除残缺的页面，其他业务路由保留。
export function withoutRoster<T extends Route>(routes: readonly T[]): T[] {
  return routes
    .filter((row) => !belongs(row.path) && !belongs(row.component))
    .map((row) =>
      row.children ? { ...row, children: withoutRoster(row.children) } : row,
    );
}

// 校验服务端给出的组件，拒绝从其他路径借用人员页面。
export function filterRoster(routes: RouteRecordStringComponent[]) {
  const rows = collect(routes).filter(
    (row) => belongs(row.path) || belongs(row.component),
  );
  if (
    rows.length === 0 ||
    (hasRosterRoutes(routes) && rows.every((row) => matches(row)))
  )
    return routes;
  return withoutRoster(routes);
}

// 路径与组件都属于受控命名空间。
function belongs(value: unknown) {
  return (
    typeof value === 'string' &&
    !/^\/app\/personnel\/(?:entry|move|exit)(?:\/index)?$/.test(value) &&
    (value === rosterPath || value.startsWith(`${rosterPath}/`))
  );
}

// 列表和详情仅接受各自对应的组件。
function matches(row: Route) {
  return row.path === rosterPath
    ? row.component === `${rosterPath}/index`
    : row.component === `${rosterPath}/detail/index`;
}

// 新版分组菜单进入日名册，旧版入口继续遵守原详情路由约定。
export function isDailyMenu(routes: readonly Route[]) {
  return grouped(collect(routes));
}
