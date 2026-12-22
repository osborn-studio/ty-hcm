// 适配 Holo 13292f8c permission.ts 的 buildPermissionTree 两次装配方式。
// 目录接口直接返回菜单及动作的数值父子关系，不再按名称寻找所属组。
import type { Row } from '#/views/app/directory/model';

interface PermissionNode {
  key: number; // 真实授权编号
  code: string; // 目录内稳定编码
  title: string; // 服务端显示名称
  children: PermissionNode[]; // 本菜单允许的动作
}

// 权限树单独保留每个菜单的查看权限，忽略缺少所属菜单的动作。
export function permissionTree(rows: Row[]): PermissionNode[] {
  const groups = new Map<number, PermissionNode>();
  const actions: { node: PermissionNode; parent: number }[] = [];
  for (const { id, code, name, parentId, status, type } of rows) {
    if (status !== 'ON' || !id || !code || !name) continue;
    const node = { key: id, code, title: name, children: [] };
    if (type === 'MENU' && !parentId) groups.set(id, node);
    if (type === 'ACTION' && parentId) actions.push({ parent: parentId, node });
  }
  // 父节点与子节点在响应中的顺序没有限制。
  for (const { parent, node } of actions) {
    groups.get(parent)?.children.push(node);
  }
  return [...groups.values()];
}

// 维护依赖查看。只开查看时不自动授予维护，取消查看则清除同一分支动作。
export function togglePermission(
  tree: PermissionNode[],
  selected: number[],
  key: number,
) {
  const next = new Set(selected);
  const root = parentMenu(tree, key);
  if (!root) return selected;
  if (next.has(key)) {
    next.delete(key);
    // 撤销根节点时仅移除本分支。
    if (key === root.key)
      for (const child of root.children) next.delete(child.key);
  } else {
    next.add(root.key);
    next.add(key);
  }
  return [...next];
}

// 从菜单或动作编号定位所在分支。
function parentMenu(tree: PermissionNode[], key: number) {
  return tree.find(
    (r) => r.key === key || r.children.some((a) => a.key === key),
  );
}
