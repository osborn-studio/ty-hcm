// 图47、48由获权动作决定每个请求，只对当前单据的实际版本操作。
import type { Row } from './list';
import type { Command } from './workflow';

import { actionPayload } from '../personnel-entry/actions';
import { validDay } from './issue';
import { actionsFor } from './list';

export interface Values {
  lastDay?: string; // 拟定的新末日
  reason?: string; // 申请原因
  member?: number; // 当前获权接手候选
}
export const dateActions = ['RESTORE_EXIT', 'RESCHEDULE_EXIT'];
export const changes = [...dateActions, 'CANCEL_EXIT', 'REVOKE_EXIT'];
const original = new Set(['CONFIRM_EXIT', 'EXIT_REPLACE']);

// 提交资格在服务端复核，日期规则在用户填写时即时说明。
export function changeProblem(row: Row, action: string, values: Values) {
  if (!actionsFor(row).includes(action)) return 'conflict';
  if (!changes.includes(action)) return;
  if (!values.reason?.trim()) return 'needReason';
  const day = values.lastDay ?? '';
  if (dateActions.includes(action) && !validDay(day)) return 'badDate';
  if (!row.effectiveOn) return 'conflict';
  if (action === 'RESTORE_EXIT' && day <= row.effectiveOn) return 'laterOnly';
  if (action === 'CANCEL_EXIT' || action === 'RESCHEDULE_EXIT') {
    if (row.today && row.effectiveOn < row.today) return 'confirmFirst';
    if (action === 'RESCHEDULE_EXIT' && row.today && day < row.today)
      return 'past';
    if (action === 'RESCHEDULE_EXIT' && day === row.effectiveOn)
      return 'sameDay';
  }
}

// 交给共用审批动作时只提供单据定位，关联申请不随原单传递。
export function locationFor(row: Row) {
  const { caseId, revisionNo, version, generation } = row;
  return { caseId, revisionNo, version, generation };
}

// 接手候选与撤回定位沿用工作台统一格式。
function ordinary(row: Row, action: string, values: Values): Command {
  if (action === 'WITHDRAW_CHANGE') {
    return actionPayload({
      row: locationFor(row.linked ?? {}),
      action: 'WITHDRAW',
    });
  }
  if (['RECHECK_EXIT', 'REVISE', 'SUBMIT'].includes(action))
    return identity(row, action);
  return actionPayload({
    row: locationFor(row),
    action,
    reason: values.reason,
    member: values.member,
  });
}

// 只传修订定位，不携带办理登记或其他业务内容。
function identity(row: Row, action: string) {
  const { caseId, revisionNo, version: expectedVersion } = row;
  return {
    caseId,
    revisionNo,
    expectedVersion,
    action,
    generation: Number(row.generation ?? 0),
  };
}

// 改期和更正共用日期结构，撤销和延后互斥。
function amendment(action: string, values: Values): Command {
  if (original.has(action)) return { action };
  const reason = values.reason?.trim();
  if (action === 'CANCEL_EXIT') return { action, reason };
  const revoke = action === 'REVOKE_EXIT';
  return {
    action: revoke ? 'RESTORE_EXIT' : action,
    reason,
    exitChange: {
      lastDay: revoke ? undefined : values.lastDay,
      revoke: revoke || undefined,
    },
  };
}

// 确认和替代只传原定位，不给调用方改写申请的机会。
export function actionBody(row: Row, action: string, values: Values): Command {
  const subject = action === 'RECHECK_EXIT' ? (row.linked ?? row) : row;
  const { caseId, revisionNo, expectedVersion } = identity(subject, action);
  const problem = changeProblem(row, action, values);
  if (problem || !caseId || !revisionNo || !expectedVersion)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  if (!changes.includes(action) && !original.has(action))
    return ordinary(subject, action, values);
  if (!row.executionVersion)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return {
    ...identity(row, action),
    executionVersion: row.executionVersion,
    ...amendment(action, values),
  };
}

// 提交与最终办理分开，不根据请求内容改写在职状态。
export function resultHint(reply: { execution?: string; state?: string }) {
  if (reply.execution === 'BLOCKED') return 'blockedResult';
  if (reply.execution === 'CHECKING') return 'unknown';
  return reply.state === 'PENDING' ? 'submitted' : 'refreshResult';
}
