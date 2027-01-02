// 离职走到哪一步、交接还差什么，只按后端给的进度和公司当天计算。
import type { Row } from './list';

import zh from '../../../locales/langs/zh-CN/personnelExit.json';
import { say } from '../workflow/tickets/text';

const keys = ['submit', 'approve', 'last', 'confirm'] as const;
// 每种进度对应正在办的那一步。取消和结果没查清时不画步骤。
const positions: Record<string, number> = {
  [zh.draft]: 0,
  [zh.pending]: 1,
  [zh.blocked]: 1,
  [zh.ready]: 2,
  [zh.failed]: 3,
  [zh.applied]: 4,
};

// 过了最后工作日就轮到确认离职。
function position({ effectiveOn, progress, today }: Row) {
  const now = positions[progress ?? ''];
  const passed = effectiveOn && today && today > effectiveOn;
  return now === 2 && passed ? 3 : now;
}

// 卡住的写在正在办的那一步，最后工作日写日期。
function note(row: Row, index: number, now: number) {
  const stuck = [zh.blocked, zh.failed].includes(row.progress ?? '');
  if (stuck && index === now) return say('exitSteps.stuck');
  return keys[index] === 'last' ? row.effectiveOn : undefined;
}

export function exitSteps(row: Row) {
  const now = position(row);
  if (now === undefined) return [];
  return keys.map((key, index) => {
    const waiting = index === now ? ('now' as const) : ('wait' as const);
    return {
      key,
      note: note(row, index, now),
      state: index < now ? ('done' as const) : waiting,
      title: say(`exitSteps.${key}`),
    };
  });
}

// 办完和取消的不再提醒到期。
export function dueDay(row: Row) {
  const closed = [zh.applied, zh.cancelled].includes(row.progress ?? '');
  return closed ? undefined : row.effectiveOn;
}

const finished = new Set(['CLOSED', 'NOT_APPLICABLE']);

// 更正以后旧记录仍然列出，但不重复计算。
export function handoverSummary<T extends { state: string }>(
  rows: readonly T[],
  items: readonly { superseded?: boolean }[],
) {
  const current = rows.filter((_, index) => !items[index]?.superseded);
  const left = current.filter((row) => !finished.has(row.state));
  return { done: current.length - left.length, left };
}

// 没有权限时所有行都不带负责人，这时不写，不能说成没有负责人。
export function ownerText(
  rows: readonly { owner?: string }[],
  row: { owner?: string },
) {
  if (rows.every(({ owner }) => owner === undefined)) return '';
  return row.owner
    ? say('exitEdit.owner', { name: row.owner })
    : say('exitEdit.noOwner');
}
