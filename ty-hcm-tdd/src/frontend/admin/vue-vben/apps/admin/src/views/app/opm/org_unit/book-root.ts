// 单树账套的组织编辑约束共用于抽屉、表单和写入载荷。
import type { Row } from '../../directory/model';

import { change } from '../../directory/model';

// 只有企业级的完整可写目录能指认当前企业的根组织。
interface OrganizationAccess {
  books: boolean; // 本次会话是否处于选账模式
  rootId?: number; // 允许编辑的企业目录根编号
  writable: boolean; // 本次会话可以创建、编辑组织
}

// 账套标识只决定是否应用根规则，不能当作目录写权限。
export function organizationAccess(
  codes: string[],
  rows: Row[],
): OrganizationAccess {
  const books = codes.includes('hcm:books:enabled');
  const writable =
    codes.includes('directory:org:read') &&
    codes.includes('directory:org:write');
  // 旧版目录可有多个顶级组织，沿用原有授权。
  if (!books) return { books, writable };
  // 只读账套返回的第一个节点不一定是企业根。
  if (!writable || codes.includes('hcm:books:required'))
    return { books, writable: false };
  const roots = rows.filter((row) => !row.parentId);
  const root = roots[0];
  // 候选取自完整目录，存在歧义时禁止选第一条代替。
  if (roots.length !== 1 || !root?.id || root.status !== 'ON')
    return { books, writable: false };
  return { books, rootId: root.id, writable };
}

// 始终依据服务器回读的目标编号，不能信任草稿里的父节点。
export function rootLocked(access: OrganizationAccess, original: Row) {
  return access.rootId !== undefined && original.id === access.rootId;
}

// 除界面禁用外，生成变更掩码之前再次隔离受保护字段。
export function organizationChange(
  access: OrganizationAccess,
  original: Row,
  draft: Row,
  key: string,
) {
  if (!access.writable) return;
  // 根仅保留允许修改的差异，禁止越过控件提交根字段。
  if (rootLocked(access, original)) {
    const { code, parentId, status, type } = original;
    return change(
      'org',
      original,
      { ...draft, code, parentId, status, type },
      key,
    );
  }
  // 下级组织不得提交空上级或零值，旧目录仍允许独立顶层组织。
  if (access.books && (!draft.parentId || draft.parentId < 1)) return;
  return change('org', original, draft, key);
}
