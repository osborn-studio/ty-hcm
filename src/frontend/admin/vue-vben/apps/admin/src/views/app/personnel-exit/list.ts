// 图45的授权行与查询页签，按接口中文键计数。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import zh from '../../../locales/langs/zh-CN/personnelExit.json';

type List = PersonnelGroups['exit']['ListPersonnelExits'];
export type Filters = Parameters<List>[0];
type BaseRow = Partial<NonNullable<PersonnelResult<List>['items']>[number]>;
export type Link = {
  active?: boolean; // 仍在办理
  execution?: string; // 执行进度
  kind?: string; // 关联业务
  lastDay?: string; // 拟截止日
  state?: string; // 审批状态
} & Omit<BaseRow, 'linked'>;
export type RawRow = {
  blockedReason?: string; // 已核阻碍
  businessDay?: string; // 公司日期
  handledBy?: string; // 实际处置人
  linked?: Link[]; // 历次变动
  purgeHold?: string; // 暂缓原因
  purgeOn?: string; // 预计清除
} & Omit<BaseRow, 'linked'>;
export type Row = {
  changePending?: boolean; // 已发起改动未办完
  history?: Link[]; // 原单和关联申请
  linked?: Row; // 关联申请的办理定位
  today?: string; // 公司办理当天
} & Omit<RawRow, 'linked'>;

// 七种办理进度及全部。
export function exitTabs(counts: Record<string, string> = {}) {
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
  return tabs.map((name) => ({ name, key: zh[name], count: counts[zh[name]] }));
}

// 在办改动和已过期的安排均不能重复申请。
function conflict(row: Row, action: string) {
  const overdue =
    row.situation === zh.overdue || row.actions?.includes('CONFIRM_EXIT');
  if (action === 'CONFIRM_EXIT') return row.changePending;
  if (
    ['CANCEL_EXIT', 'EXIT_REPLACE', 'RESCHEDULE_EXIT', 'RESTORE_EXIT'].includes(
      action,
    )
  ) {
    return row.changePending || (action !== 'EXIT_REPLACE' && overdue);
  }
  return false;
}

// 只分派原单已接入的操作。受阻处置和单项交接在各自的页面办理。
const operations = new Set([
  'CANCEL_EXIT',
  'CONFIRM_EXIT',
  'DELETE',
  'EDIT',
  'EXIT_REPLACE',
  'FOLLOWUP',
  'QUERY',
  'RECHECK_EXIT',
  'RESCHEDULE_EXIT',
  'RESTORE_EXIT',
  'REVISE',
  'SUBMIT',
  'TAKE_OVER',
  'VIEW',
  'WITHDRAW',
  'WITHDRAW_CHANGE',
]);

// 受阻处置只在当前情况列提供工作台入口。
export function hasBlock(row: Row) {
  return (
    !!row.blockedReason ||
    [zh.blocked, zh.failed].includes(row.tab ?? '') ||
    row.actions?.some((x) =>
      ['CONTINUE', 'REASSIGN', 'TERMINATE', 'VERIFY_EXIT_REPLACEMENT'].includes(
        x,
      ),
    )
  );
}

// 获准更正时分为日期延后和撤销，无授权不显示。
export function actionsFor(row: Row) {
  const result = new Set<string>();
  for (const action of row.actions ?? []) {
    if (row.progress === zh.checking && !['QUERY', 'VIEW'].includes(action))
      continue;
    if (conflict(row, action) || !operations.has(action)) continue;
    result.add(action);
    if (action === 'RESTORE_EXIT') result.add('REVOKE_EXIT');
  }
  return [...result];
}

// 保留线稿顺序，无权的字段不进入列设置。
export const widths = {
  employeeName: 96,
  staffNo: 100,
  storeName: 68,
  positionName: 82,
  exitReason: 92,
  effectiveOn: 115,
  progress: 94,
  handover: 66,
  situation: 176,
  owner: 90,
  handledBy: 100,
  // 单行放两个常用操作，多余按钮换行，保留工号和当前情况的列宽。
  actions: 170,
};

// 只取本页至少一行可见的列。
export function fieldsFor(rows: Row[]) {
  return (Object.keys(widths) as (keyof typeof widths)[]).filter((field) =>
    rows.some((row) => {
      if (
        field === 'situation' &&
        (row.purgeOn || row.purgeHold || hasBlock(row) || row.history?.length)
      )
        return true;
      return field === 'actions'
        ? actionsFor(row).length > 0
        : row[field] !== undefined;
    }),
  );
}
