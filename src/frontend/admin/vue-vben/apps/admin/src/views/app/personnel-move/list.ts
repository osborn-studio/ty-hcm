// 图41的名单和图42的类型顺序，中文筛选值来自已发布的词典。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import labels from '../../../locales/langs/zh-CN/personnel.json';
import zh from '../../../locales/langs/zh-CN/personnelMove.json';
import { entryFilters } from '../personnel-entry/list';

// 名单返回的所有标识沿用原文。
type List = PersonnelGroups['move']['ListPersonnelMoves'];
export type Row = Partial<NonNullable<PersonnelResult<List>['items']>[number]>;
export type Filters = Parameters<List>[0];
// 业务轴与详情动作、公共类型词典的对应关系。
export const choices = {
  PROBATION: ['regularize', labels.move_PROBATION],
  TRANSFER: ['transfer', labels.move_TRANSFER],
  GRADE: ['promote', labels.move_PROMOTE],
  PAY: ['pay_change', labels.move_PAY],
  SECONDMENT: ['secondment', labels.move_SUPPORT],
  PART_TIME: ['secondment', labels.move_ADD_PART],
  END_PART: ['secondment', labels.move_END_PART],
  END_SUPPORT: ['secondment', labels.move_END_SUPPORT],
  RELATION: ['relation_change', labels.move_TYPE],
} as const;
export type Kind = keyof typeof choices;
export const kinds = Object.keys(choices) as Kind[];

// 结束办理要求有对应记录，后台仍会在预览时复验有效期。
export function kindsFor(row: {
  actions?: string[];
  posts?: { kind?: string }[];
}) {
  return kinds.filter((kind) => {
    if (!row.actions?.includes(choices[kind][0])) return false;
    if (kind === 'END_SUPPORT')
      return row.posts?.some((p) => p.kind === 'SECONDMENT');
    if (kind === 'END_PART')
      return row.posts?.some((p) => p.kind === 'PART_TIME');
    return true;
  });
}

// 空页签也展示零件数。旧名单将卡住的单据归入审批中。
export function moveTabs(counts: Record<string, string> = {}) {
  const tabs = [
    'all',
    'draft',
    'pending',
    'blocked',
    'ready',
    'failed',
    'applied',
    'cancelled',
  ] as const;
  return tabs
    .filter((name) => name !== 'blocked' || zh.blocked in counts)
    .map((name) => ({ name, key: zh[name], count: counts[zh[name]] }));
}

// 入职与异动共用的日期、工号和门店格式。
export function moveFilters(values: Record<string, unknown>): Filters {
  const { keyword, storeId, from, to } = entryFilters(values);
  const type = kinds.find((k) => choices[k][1] === values.moveType);
  return { keyword, storeId, from, to, moveType: type && choices[type][1] };
}

// 不因具备编辑权而显示删除。只接受未送审的第一稿。
export function firstDraft(row: Row) {
  return (
    row.progress === zh.draft &&
    row.revisionNo === '1' &&
    row.generation === '0'
  );
}

// 结果未知时去除全部写入入口。
export function actionsFor(row: Row) {
  return [...new Set(row.actions)].filter((action) => {
    if (row.progress === zh.checking) return ['QUERY', 'VIEW'].includes(action);
    if (action === 'DELETE') return firstDraft(row);
    return /^[A-Z_]+$/.test(action) && Object.hasOwn(zh, action);
  });
}

// 只按本页已授权字段显示，整列无权时不进入列设置。
export const widths = {
  employeeName: 96,
  staffNo: 78,
  moveType: 115,
  content: 265,
  effectiveOn: 110,
  progress: 102,
  situation: 188,
  owner: 96,
  actions: 182,
};
export function fieldsFor(rows: Row[]) {
  const fields = Object.keys(widths) as (keyof typeof widths)[];
  return fields.filter((key) =>
    rows.some((row) =>
      key === 'actions' ? actionsFor(row).length > 0 : row[key] !== undefined,
    ),
  );
}
