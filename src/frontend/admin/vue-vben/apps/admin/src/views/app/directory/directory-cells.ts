// 每一格写什么。名称只从有权看到的目录里取，取不到就说没有读到。
import type { DirectoryOptions, Row } from './model';

import { historyCell } from '../opm/org_unit/history';

/** 一格要用到的目录、语言和取词方法。 */
export interface CellContext {
  /** 组织来自业务日版本。 */
  businessTree?: boolean;
  /** 界面语言，日期和负责人用。 */
  locale?: string;
  /** 有权看到的关联目录。 */
  options: DirectoryOptions;
  /** 取本页词条。 */
  t: (key: string) => string;
  /** 取公用词条。 */
  w: (key: string) => string;
}

// 这些格子存的是编号，要换成名字。
const links: Record<string, keyof DirectoryOptions> = {
  orgUnitIds: 'org',
  positionIds: 'position',
  roleIds: 'role',
};
// 这些格子是数字，服务端会省略 0。
const numbers = new Set([
  'headcount',
  'memberIds',
  'permissionIds',
  'sortOrder',
]);

/** 编号换成名字。没有编号写没有记录，有编号却没有名字写没有读到。 */
function linked(ids: number[], rows: Row[], w: CellContext['w']) {
  if (ids.length === 0) return w('none');
  const names = rows
    .filter((row) => row.id && ids.includes(row.id))
    .map((row) => row.name);
  return names.join('、') || w('unread');
}

/** 一格的文字。 */
export function cellText(row: Row, key: string, context: CellContext) {
  const { businessTree, locale, options, t, w } = context;
  if (businessTree && key.startsWith('org'))
    return historyCell(row, key, t, locale);
  if (key === 'origin')
    return row.definition?.kind ? t(row.definition.kind) : w('unread');
  const value = row[key as keyof Row];
  if (key === 'type') return value ? t(`kind.${value}`) : w('none');
  const source = links[key];
  if (source) return linked((value as number[]) ?? [], options[source], w);
  if (Array.isArray(value)) return value.length;
  if (numbers.has(key)) return (value as number | undefined) ?? 0;
  return (value as string | undefined) || w('none');
}

/** 状态的图形和文字。启用是正常，其余只作说明。 */
export function rowState(row: Row, definitions: boolean) {
  if (definitions) {
    const state = row.definition?.state;
    return { good: state === 'ENABLED', text: state ?? '' };
  }
  const good = ['NORMAL', 'ON'].includes(row.status ?? '');
  return { good, text: good ? 'on' : 'off' };
}

/** 手机上没有树形列，按上下级排好，再用缩进表示层级。 */
export function nestedRows(rows: Row[], parent = 0, depth = 0) {
  const ids = new Set(rows.map((row) => row.id));
  const above = (row: Row) =>
    row.parentId && ids.has(row.parentId) ? row.parentId : 0;
  const nested: { depth: number; row: Row }[] = [];
  for (const row of rows) {
    if (above(row) !== parent || !row.id) continue;
    nested.push({ depth, row }, ...nestedRows(rows, row.id, depth + 1));
  }
  return nested;
}
