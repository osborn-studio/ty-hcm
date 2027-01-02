// 一行露哪个动作、哪些收进「更多」。有没有动作只看原来的权限条件，这里不放宽。
import type { Resource, Row } from './model';

import { canEditTree } from '../permission/role/definitions';
import { suitableRole } from './business';

/** 行上可能有的动作，名字与测试编号一致。 */
export type RowAction =
  | 'access-detail'
  | 'business'
  | 'edit'
  | 'members'
  | 'org-review'
  | 'role-detail';

/** 目录页给出的权限条件。 */
export interface RowRules {
  /** 选账后原目录只改权限树。 */
  bookRole: boolean;
  /** 有工作台业务办理。 */
  business: boolean;
  /** 组织来自业务日版本。 */
  businessTree?: boolean;
  /** 角色来自企业定义。 */
  definitions: boolean;
  /** 能核查单人权限。 */
  inspectUser?: boolean;
  /** 能看成员。 */
  members: boolean;
  /** 哪一类目录。 */
  resource: Resource;
  /** 能修改。 */
  writable: boolean;
}

/** 一行上的动作安排。 */
export interface RowPlan {
  /** 直接露出来的动作。 */
  main?: RowAction;
  /** 收进「更多」的动作。 */
  more: RowAction[];
  /** 不能修改时说明原因，可以修改时为空。 */
  note: '' | 'locked' | 'readonly';
}

/** 修改这一行的动作，没有就说明原因。 */
function change(row: Row, rules: RowRules): RowAction | RowPlan['note'] {
  const { bookRole, businessTree, definitions, resource, writable } = rules;
  if (businessTree && writable && row.status !== 'OFF') return 'org-review';
  if (row.protected && resource === 'role' && !definitions) return 'locked';
  if (!businessTree && writable && (!bookRole || canEditTree(row)))
    return 'edit';
  return definitions ? '' : 'readonly';
}

/** 第一个动作露出来，其余按原来的先后收起。 */
export function rowActions(row: Row, rules: RowRules): RowPlan {
  const { business, definitions, inspectUser, members, resource } = rules;
  const edit = change(row, rules);
  const blocked = edit === '' || edit === 'locked' || edit === 'readonly';
  const all: [boolean, RowAction][] = [
    [definitions, 'role-detail'],
    [!blocked, edit as RowAction],
    [members && (!definitions || !!row.version), 'members'],
    [!!inspectUser && resource === 'user' && !!row.id, 'access-detail'],
    // 业务办理只对用户和已启用的业务角色有用，其余不留空入口。
    [business && (resource === 'user' || !!suitableRole(row)), 'business'],
  ];
  const [main, ...more] = all.flatMap(([allowed, key]) =>
    allowed ? [key] : [],
  );
  return { main, more, note: blocked ? edit : '' };
}
