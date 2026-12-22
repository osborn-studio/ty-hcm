// 目录权限树只接受服务端返回的有效菜单和动作。
import { describe, expect, it } from 'vitest';

import { permissionTree, togglePermission } from '../role-permissions';

const rows = [
  {
    id: 2,
    parentId: 1,
    name: '维护组织',
    type: 'ACTION',
    code: 'directory:org:write',
    status: 'ON',
  },
  // 两个菜单分别判定。
  {
    id: 1,
    name: '查看组织',
    type: 'MENU',
    code: 'directory:org:read',
    status: 'ON',
  },
  {
    id: 3,
    name: '查看角色',
    type: 'MENU',
    code: 'directory:role:read',
    status: 'ON',
  },
  // 另有缺失父节点和停用的权限。
  {
    id: 4,
    parentId: 9,
    name: '无法归类',
    type: 'ACTION',
    code: 'unknown',
    status: 'ON',
  },
  { id: 7, name: '停用菜单', type: 'MENU', code: 'off', status: 'OFF' },
];

describe('holo 角色权限树', () => {
  // 子项可能排在父级之前。
  it('按编号挂接允许分配的动作，不显示孤儿或停用项', () => {
    const tree = permissionTree(rows);
    expect(tree.map((r) => r.key)).toEqual([1, 3]);
    expect(tree[0]?.children.map((r) => r.key)).toEqual([2]);
    expect(tree[0]?.children[0]?.code).toBe('directory:org:write');
  });
  it('查看和维护可以分别勾选，查看不隐含维护', () => {
    const tree = permissionTree(rows);
    expect(togglePermission(tree, [], 1)).toEqual([1]);
    expect(togglePermission(tree, [1], 2)).toEqual([1, 2]);
    expect(togglePermission(tree, [1, 2], 2)).toEqual([1]);
  });
  // 取消菜单时只撤销本分支，不改变其他授权和初始数据。
  it('维护带上查看前置，取消查看同步撤销本分支的维护', () => {
    const tree = permissionTree(rows);
    const before = [3];
    const granted = togglePermission(tree, before, 2);
    expect(granted).toEqual([3, 1, 2]);
    expect(togglePermission(tree, granted, 1)).toEqual(before);
    expect(togglePermission(tree, before, 4)).toEqual([3]);
    expect(before).toEqual([3]);
  });
});
