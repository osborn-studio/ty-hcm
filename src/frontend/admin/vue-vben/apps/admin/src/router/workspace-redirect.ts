// 只转换三个已登记的收藏地址。不转发旧版本的查询、票据或提交参数。
const targets: Record<string, [string, string]> = {
  '/hcm/accounts': ['/app/opm/user/list', 'directory:user:read'],
  '/hcm/roles': ['/app/permission/role', 'directory:role:read'],
  '/hcm/home': ['/app/workbench', 'hcm:directory:workspace'],
};

// 原版路径保持原样，整合版需同时具备服务端动作和菜单。
export function workspaceRedirect(
  path: string,
  codes: string[],
  menu: string[],
) {
  if (
    !codes.includes('hcm:directory:workspace') ||
    !Object.hasOwn(targets, path)
  )
    return;
  const destination = targets[path];
  if (!destination) return;
  const [target, code] = destination;
  if (codes.includes(code) && menu.includes(target)) return target;
  return menu.includes('/app/workbench') ? '/app/workbench' : '/403';
}
