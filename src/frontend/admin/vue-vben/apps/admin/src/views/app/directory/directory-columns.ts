// 四类目录各列哪些内容。没有权限看的关联不生成列，也不留占位。
import type { Resource, Row } from './model';
import type { RowRules } from './row-actions';

import type { VxeGridProps } from '#/adapter/vxe-table';

/** 生成列要用到的条件。 */
export interface ColumnRules extends RowRules {
  /** 能不能看某一类关联。 */
  has: (kind: string) => boolean;
}

// 这些列来自别的目录，要有那一类的查看权限。
const checks: Record<string, Resource> = {
  leaderName: 'user',
  memberIds: 'user',
  orgUnitName: 'org',
  orgUnitIds: 'org',
  positionIds: 'position',
  roleIds: 'role',
};

/** 组织按有没有业务日版本分两套，角色按有没有企业定义分两套。 */
function names(rules: ColumnRules): string[] {
  const { businessTree, definitions, resource } = rules;
  const dated = ['orgCategory', 'orgBrand', 'orgOwner', 'orgPeriod', 'orgPath'];
  const all: Record<Resource, string[]> = {
    org: businessTree
      ? ['name', 'code', ...dated]
      : ['name', 'code', 'type', 'leaderName', 'sortOrder'],
    position: ['name', 'code', 'type', 'orgUnitName', 'headcount'],
    user: ['realname', 'username', 'orgUnitIds', 'positionIds', 'roleIds'],
    role: definitions
      ? ['name', 'origin', 'permissionIds', 'memberIds']
      : ['name', 'code', 'permissionIds', 'memberIds', 'sortOrder'],
  };
  return all[resource];
}

/** 本次看得到的内容，第一项是名称。 */
export function fieldNames(rules: ColumnRules) {
  return names(rules).filter((key) => !checks[key] || rules.has(checks[key]));
}

/** 写在名称下面的编码或登录名，不单独占一列。组织树的编码仍是一列。 */
export function underName(rules: ColumnRules) {
  if (rules.resource === 'org') return undefined;
  return names(rules).find((key) => ['code', 'username'].includes(key));
}

/** 操作列按有没有「更多」定，其余给够读的最小宽度，有空余时平分。 */
function width(field: string, rules: ColumnRules) {
  const { business, definitions, inspectUser, members } = rules;
  if (field === 'actions')
    return business || definitions || inspectUser || members ? 164 : 112;
  if (field === 'orgPath') return 260;
  if (field === 'orgPeriod') return 255;
  return field === 'status' ? 88 : 96;
}

/** 列的标题。通用目录只数通用权限，不能让人以为包含业务模板。 */
export function columnTitle(field: string, rules: ColumnRules) {
  return rules.bookRole && field === 'permissionIds'
    ? 'generalPermissions'
    : field;
}

/** 名称列按实际行高换行，操作列固定在右边。 */
export function directoryColumns(
  rules: ColumnRules,
  t: (key: string) => string,
): VxeGridProps<Row>['columns'] {
  const under = underName(rules);
  const shown = fieldNames(rules).filter((key) => key !== under);
  return [...shown, 'status', 'actions'].map((field, index) => ({
    title: t(columnTitle(field, rules)),
    field,
    treeNode: rules.resource === 'org' && index === 0,
    // 长名称和展开的「更多」都按实际行高排，不裁掉。
    showOverflow: false,
    fixed: field === 'actions' ? 'right' : undefined,
    width: field === 'actions' ? width(field, rules) : undefined,
    minWidth: index === 0 ? 200 : width(field, rules),
    align: 'left',
    slots: { default: ['actions', 'status'].includes(field) ? field : 'entry' },
  }));
}
