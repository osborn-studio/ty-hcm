// 把后端给的单据分成三类：等我批准、等我处理、等别人。只看进度和动作，不按角色猜。
import type { Ticket } from '../../personnel/approval/desk';
import type { Task } from './rules';

import type { PersonnelGroups, PersonnelResult } from '#/api';

import zh from '#/locales/langs/zh-CN/personnelMove.json';

import { registration } from '../../personnel/approval/registry';
import { rowFor } from '../../personnel-exit/detail';
import { taskFor } from './rules';

type List = PersonnelGroups['entry']['ListPersonnelEntries'];
/** 入职、异动、离职三张清单的行是同一种结构。 */
export type Row = Partial<NonNullable<PersonnelResult<List>['items']>[number]>;
/** 三张清单。 */
export type ListKey = 'entry' | 'exit' | 'move';

/** 今日里的一件事。不带变更内容和情况说明，里面可能有工资和证件。 */
export interface TodayItem {
  blockedReason?: string; // 卡住的原因，只在蓝块里说明
  dated: 'effective' | ListKey; // 日期叫什么：入职日期、最后工作日、生效日期
  day?: string; // 单据上的日期
  group: 'approve' | 'do' | 'wait'; // 等我批准、等我处理、等别人
  handover?: { done: string; total: string }; // 离职交接办了几项
  id: string; // 去重用，同一张单只列一次
  matter: string; // 什么单据
  name?: string; // 员工姓名，没有权限时后端不给
  note?: string; // 异动的具体类型
  place?: string; // 门店和岗位
  progress?: string; // 办理进度
  task: Task; // 要做的事
  to: { name: string; query?: Record<string, string> }; // 进哪个现有页面
  waiting?: string; // 现在等谁
}

/** 三张清单各自的页面和单据类型。 */
const pages = {
  entry: { matter: 'ENTRY', name: 'PersonnelEntry' },
  exit: { matter: 'EXIT', name: 'PersonnelExit' },
  move: { matter: 'MOVE', name: 'PersonnelMove' },
} as const;

/** 办完或取消的页签，不再列出。 */
const closed = new Set([zh.applied, zh.cancelled, '已入职']);

/** 待办里「要我做什么」对应的事，没登记的按一般处理。 */
const required: Record<string, Task> = {
  审批: 'approve',
  确认接收: 'receive',
  核实原工号: 'staffNo',
  核对同名员工: 'name',
  核对银行卡: 'card',
};

/** 门店和岗位有哪个写哪个。 */
function placeOf(row: { positionName?: string; storeName?: string }) {
  return [row.storeName, row.positionName].filter(Boolean).join(' · ');
}

/** 有单号按单号去重，独立核对没有单号，用核对编号。 */
function idOf(row: Ticket) {
  const known = row.caseId && row.caseId !== '0';
  return known
    ? `case:${row.caseId}`
    : ['desk', row.kind, row.resultRef, row.personId].join(':');
}

/** 单据上的日期叫什么，由单据类型决定。 */
function datedOf(kind?: string): TodayItem['dated'] {
  if (kind === 'ENTRY') return 'entry';
  return kind === 'EXIT' ? 'exit' : 'effective';
}

/** 待办和卡住的单据。卡住的要带页签才能打开。 */
export function deskItems(rows: Ticket[] = [], blocked = false): TodayItem[] {
  return rows.map((row) => {
    const task = blocked
      ? 'stuck'
      : (required[row.requiredAction ?? ''] ?? 'other');
    const approve = task === 'approve' || task === 'receive';
    const caseId = row.caseId ?? '';
    return {
      blockedReason: blocked ? row.blockedReason : undefined,
      dated: datedOf(row.kind),
      day: row.effectiveOn || undefined,
      group: approve ? 'approve' : 'do',
      id: idOf(row),
      matter: registration(row)?.key ?? row.kind ?? '',
      // 接收确认只给接收店看姓名、岗位和日期，不补门店。
      name: row.employeeName,
      place: placeOf(row),
      progress: blocked ? row.progress : undefined,
      task,
      to: {
        name: 'PersonnelPending',
        query: { caseId, ...(blocked && { tab: 'blocked' }) },
      },
    };
  });
}

/** 离职后还有几项交接没办完，没有交接或已办完时不留。 */
function handoverOf(row: Row) {
  const [done, total] = (row.handover ?? '').split('/');
  return done && total && Number(done) < Number(total)
    ? { done, total }
    : undefined;
}

/** 一张清单行。已经办完的返回空。 */
function listItem(key: ListKey, row: Row, today?: string) {
  const handover = key === 'exit' ? handoverOf(row) : undefined;
  const left = row.tab === '已离职'; // 人已离职，只剩交接
  if (closed.has(row.tab ?? '') || (left && !handover)) return;
  // 离职单的关联申请也带动作，沿用离职页的合并办法。
  const actions = (key === 'exit' ? rowFor(row).actions : row.actions) ?? [];
  const mine = left ? undefined : taskFor(key, { ...row, actions }, today);
  const task: Task = mine?.task ?? (left ? 'handover' : 'wait');
  const query = { caseId: row.caseId ?? '', action: mine?.action ?? 'VIEW' };
  const item: TodayItem = {
    dated: key === 'move' ? 'effective' : key,
    day: row.effectiveOn || undefined,
    group: mine ? (task === 'approve' ? 'approve' : 'do') : 'wait',
    handover,
    id: `case:${row.caseId}`,
    // 说明单据和人，不带内容。
    matter: pages[key].matter,
    name: row.employeeName,
    note: row.moveType,
    place: placeOf(row),
    progress: row.progress,
    task,
    to: { name: pages[key].name, query },
    waiting: row.waiting,
  };
  return item;
}

/** 一张清单里还没办完的单据。today 是公司业务日，没读到时不判断到没到日子。 */
export function listItems(key: ListKey, rows: Row[] = [], today?: string) {
  return rows.flatMap((row) => listItem(key, row, today) ?? []);
}

/** 同一张单在待办和清单里都有时，只留先给的那条。 */
export function merge(groups: TodayItem[][]) {
  const seen = new Map<string, TodayItem>();
  for (const item of groups.flat())
    if (!seen.has(item.id)) seen.set(item.id, item);
  return [...seen.values()];
}
