// 用户与角色视图共用同一组关系变更资格，授权仍由后端实时复核。
import type { Resource, Row } from './model';

import { businessEntry } from './business';

export interface MemberAccess {
  actor: number; // 当前操作人
  readable: boolean; // 允许同时查看两份目录
  writable: boolean; // 允许从任一入口更改关系
}

// 已登录账号信息和角色权限缺一不可；用户页和角色页使用相同判断。
export function memberAccess(codes: string[], actor: number): MemberAccess {
  const both = (verb: string) =>
    ['role', 'user'].every((name) =>
      codes.includes(`directory:${name}:${verb}`),
    );
  const readable = both('read');
  const writable =
    readable && Number.isSafeInteger(actor) && actor > 0 && both('write');
  return { actor, readable, writable };
}

// 新建用户允许按权分配角色；禁止经办人变更本人及受保护管理员身份。
export function canEditUserRole(scope: MemberAccess, target: Row) {
  return scope.writable && !target.protected && scope.actor !== target.id;
}

// 隔离工作台只在对应的两类目录显示业务管理入口。
export function businessAccess(codes: string[], kind: Resource) {
  return businessEntry(kind, codes);
}
