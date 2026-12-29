// 图45的授权行与查询页签，按接口中文键计数。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import zh from '../../../locales/langs/zh-CN/personnelExit.json';

type List = PersonnelGroups['exit']['ListPersonnelExits'];
export type Filters = Parameters<List>[0];
type BaseRow = Partial<NonNullable<PersonnelResult<List>['items']>[number]>;
export type Link = Omit<BaseRow, 'linked'> & {
  active?: boolean; // 仍在办理
  execution?: string; // 执行进度
  state?: string; // 审批状态
  kind?: string; // 关联业务
  lastDay?: string; // 拟截止日
};
export type RawRow = Omit<BaseRow, 'linked'> & {
  linked?: Link[]; // 历次变动
  businessDay?: string; // 公司日期
  purgeOn?: string; // 预计清除
  purgeHold?: string; // 暂缓原因
  handledBy?: string; // 实际处置人
  blockedReason?: string; // 已核阻碍
};
export type Row = Omit<RawRow, 'linked'> & {
  history?: Link[]; // 原单和关联申请
  today?: string; // 公司办理当天
  linked?: Row; // 关联申请的办理定位
  changePending?: boolean; // 已发起改动未办完
};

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
    ['RESCHEDULE_EXIT', 'CANCEL_EXIT', 'EXIT_REPLACE', 'RESTORE_EXIT'].includes(
      action,
    )
  ) {
    return row.changePending || (action !== 'EXIT_REPLACE' && overdue);
  }
  return false;
}

// 获准更正时分为日期延后和撤销，无授权不显示。
export function actionsFor(row: Row) {
  const result = new Set<string>();
  for (const action of row.actions ?? []) {
    if (row.progress === zh.checking && !['VIEW', 'QUERY'].includes(action))
      continue;
    if (
      conflict(row, action) ||
      !/^[A-Z_]+$/.test(action) ||
      !Object.hasOwn(zh, action)
    )
      continue;
    result.add(action);
    if (action === 'RESTORE_EXIT') result.add('REVOKE_EXIT');
  }
  return [...result];
}

// 保留线稿顺序，无权的字段不进入列设置。
export const widths = {
  employeeName: 96,
  staffNo: 74,
  storeName: 88,
  positionName: 84,
  exitReason: 92,
  effectiveOn: 115,
  progress: 100,
  handover: 90,
  situation: 218,
  owner: 92,
  handledBy: 100,
  actions: 208,
};

// 只取本页至少一行可见的列。
export function fieldsFor(rows: Row[]) {
  return (Object.keys(widths) as (keyof typeof widths)[]).filter((field) =>
    rows.some((row) =>
      field === 'situation' &&
      (row.purgeOn || row.purgeHold || row.blockedReason || row.history?.length)
        ? true
        : field === 'actions'
          ? actionsFor(row).length > 0
          : row[field] !== undefined,
    ),
  );
}
