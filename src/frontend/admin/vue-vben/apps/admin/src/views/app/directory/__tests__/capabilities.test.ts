// 两个入口必须核对同一组授权，业务工作台和通用目录互不替代。
import { expect, it } from 'vitest';

import { businessAccess, canEditUserRole, memberAccess } from '../capabilities';

// 用服务端的权限码区分查看与维护，角色显示名和数组长度无关。
const view = ['directory:role:read', 'directory:user:read'];
const edit = [...view, 'directory:role:write', 'directory:user:write'];
it('双方只读时不能修改，缺一项读取资格时不能查看成员', () => {
  expect(memberAccess(view, 2)).toEqual({
    actor: 2,
    readable: true,
    writable: false,
  });
  expect(memberAccess(view.slice(1), 2).readable).toBe(false);
  // 逐项确认每个授权条件。
  for (const code of edit) {
    expect(
      memberAccess(
        edit.filter((item) => item !== code),
        2,
      ).writable,
    ).toBe(false);
  }
});

// 两处入口均不能把当前登录人或受保护账号作为操作对象。
it('具备完整权限的经办人能维护他人，不能自授或修改管理员', () => {
  const scope = memberAccess(edit, 2);
  expect(canEditUserRole(scope, { id: 4 })).toBe(true);
  expect(canEditUserRole(scope, {})).toBe(true);
  expect(canEditUserRole(scope, { id: 2 })).toBe(false);
  expect(canEditUserRole(scope, { id: 4, protected: true })).toBe(false);
  expect(memberAccess(edit, 0).writable).toBe(false);
});

// 工作台操作随实际业务授权出现，不把新能力直接开放给普通目录。
it('工作台标志与业务管理权限必须同时存在', () => {
  const workspace = 'hcm:directory:workspace';
  const roles = 'hcm:role:manage';
  const users = 'hcm:account:manage';
  expect(businessAccess([workspace, roles], 'role')).toBe(true);
  expect(businessAccess([workspace, users], 'user')).toBe(true);
  expect(businessAccess([roles, users], 'role')).toBe(false);
  expect(businessAccess([workspace], 'user')).toBe(false);
  expect(businessAccess([workspace, users], 'role')).toBe(false);
  expect(businessAccess([workspace, roles], 'user')).toBe(false);
  expect(businessAccess([workspace, roles, users], 'org')).toBe(false);
});
