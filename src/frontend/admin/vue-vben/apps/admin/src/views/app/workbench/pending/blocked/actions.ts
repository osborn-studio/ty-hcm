// 按当前返回的受阻原因和动作选择处理方式，不从账号或角色推算权限。
import type { Ticket } from '../../../personnel/approval/desk';
import type { ReviewAction } from './reviews';

import { reviewKind, reviewOptions } from './reviews';

export type Pool = 'none' | 'some';
export type Action =
  | 'EXCEPTION_RETURN'
  | 'REASSIGN'
  | 'RESTORE'
  | 'SUSPEND'
  | 'TERMINATE'
  | ReviewAction;

// 只有核实无人时才能例外退回，换人必须已经重查出符合规则的人。
function approvalOptions(actions: string[], pool?: Pool): Action[] {
  if (actions.includes('SUSPEND')) return ['SUSPEND'];
  if (pool === 'some' && actions.includes('REASSIGN')) return ['REASSIGN'];
  if (pool === 'none' && actions.includes('EXCEPTION_RETURN'))
    return ['EXCEPTION_RETURN'];
  return [];
}

// 只按目前可办的阶段显示按钮，不能把回查转换为再次执行。
export function allowed(row: Ticket, pool?: Pool): Action[] {
  const { actions = [], execution, state } = row;
  if (row.pending || row.mine || disposition(row) === 'checking') return [];
  if (reviewKind(row)) return reviewOptions(row, pool);
  if (state === 'PENDING' || state === 'BLOCKED')
    return approvalOptions(actions, pool);
  if (execution !== 'BLOCKED' || state !== 'APPROVED') return [];
  const result: Action[] = [];
  // 原离职由原单处理，不能用异常终止代替取消。
  if (documentType(row) !== 'EXIT' && actions.includes('TERMINATE'))
    result.push('TERMINATE');
  if (actions.includes('RESTORE')) result.push('RESTORE');
  return result;
}

// 专项处置原因按工作台返回值翻译。
const issues: Record<string, string> = {
  APPROVAL_EMPTY: 'approval', // 原步骤无人
  RESULT_PENDING: 'checking', // 结果未知
  ARRIVAL_LOCK: 'arrivalLock', // 实际到岗日被锁
  CHANGE_LOCK: 'changeLock', // 只锁原日与实到日之间的某一天
  MOVE_LOCK: 'moveLock', // 异动日期受阻
  NUMBER_PENDING: 'numberPending', // 可用新号仍待核
  NUMBER_EXHAUSTED: 'exhausted', // 发号确已用尽
  EXIT_OWNER_LOST: 'exitOwner', // 原提交人失权
  IDENTITY_LOST: 'identityLost', // 原审批依据失效
  BASIS_INVALID: 'basisInvalid', // 批准内容已不可执行
  NAME_RECHECK: 'nameCheck', // 接手或出现同名
  NAME_PHOTO_MISSING: 'missingPhoto', // 缺证件原件
};

// 已落地的改期以最新处置对象为准。
export function documentType(row: Ticket) {
  return row.documentKind || row.kind || '';
}

// 细分实际受阻事由，审批未完成和获批后失败分别处理。
export function disposition(row: Ticket) {
  const { actions = [], execution, issue, blockedKind = '' } = row;
  const kind = documentType(row);
  if (execution === 'CHECKING' || actions.includes('CHECK')) return 'checking';
  if (Object.hasOwn(issues, blockedKind)) return issues[blockedKind];
  if (reviewKind(row)) return kind === 'NAME' ? 'nameCheck' : 'review';
  if (row.state === 'PENDING' || row.state === 'BLOCKED') return 'approval';
  if (issue === 'PER_NUMBER_EXHAUSTED') return 'exhausted';
  if (issue === 'PER_PERIOD_LOCK' && kind === 'MOVE') return 'moveLock';
  if (kind === 'ENTRY_DATE') return 'dateChange';
  // 服务端没细分时，不断言锁的就是实际到岗日。
  if (issue === 'PER_PERIOD_LOCK' && kind === 'ENTRY') return 'changeLock';
  if (
    kind === 'EXIT' &&
    ['PER_IDENTITY_LOST', 'PER_INITIATOR'].includes(issue ?? '')
  )
    return 'exitOwner';
  return 'failed';
}

// 两种锁定说法不同，处理办法相同：恢复后都要重新查验。
function arrivalLocked(row: Ticket) {
  return ['arrivalLock', 'changeLock'].includes(disposition(row) ?? '');
}

// 原离职的改期、取消和替代从离职清单办理。
export function instructions(row: Ticket) {
  return documentType(row) === 'EXIT' &&
    row.state === 'APPROVED' &&
    disposition(row) !== 'checking'
    ? 'exitOptions'
    : disposition(row);
}

// 改动未落实时不释放原安排或原编制。
const linked: Record<string, string> = {
  ENTRY_DATE: 'entryOriginal', // 入职改期
  EXIT_DATE: 'exitOriginal', // 离职改期
  RESCHEDULE_EXIT: 'exitOriginal', // 延后工作日
  EXIT_CANCEL: 'exitOriginal', // 取消离职
  CANCEL_EXIT: 'exitOriginal', // 取消离职
  REPLACE_EXIT: 'replacement', // 替代离职
  CORRECT_EXIT: 'correction', // 离职更正
  EXIT_REPLACE: 'replacement', // 原提交人失权后的替代申请
  EXIT_CORRECT: 'correction', // 已确认后更正
  RESTORE_EXIT: 'restoration', // 恢复在职
  RESOLUTION: 'ownership', // 档案归属
  MERGE: 'ownership', // 合并
  SPLIT: 'ownership', // 拆回
};

// 两种终止分别说明原单会怎样、如何再办。
export function consequence(row: Ticket, action: Action) {
  if (action !== 'TERMINATE' && action !== 'EXCEPTION_RETURN') return action;
  const kind = documentType(row);
  if (Object.hasOwn(linked, kind)) return linked[kind];
  if (action === 'EXCEPTION_RETURN')
    return kind === 'ENTRY' ? 'entryReturned' : 'draft';
  if (kind === 'EXIT') return 'exitOptions';
  if (kind === 'MOVE') return 'moveEnded';
  if (kind !== 'ENTRY') return 'ended';
  return arrivalLocked(row) ? 'arrivalEnded' : 'entryEnded';
}

// 不能把改变主意写成查实无法办理的客观事实。
function changeOfMind(text: string) {
  const plain = text.replaceAll(/[\p{P}\s]/gu, '').toLowerCase();
  return /不想(?:再|继续)?办|不办了|改变?主意|不愿(?:再|继续)?办|changedmymind|dontwantto/.test(
    plain,
  );
}

// 终止审批和关单要求可打印的单行原因，保留输入框里的全部文字。
function closingText(value: string) {
  const line = value.replaceAll(/[\r\n\t]+/gu, ' ');
  return /\p{Cc}/u.test(line) ? '' : line.trim();
}

// 终止将两项写入同一个原因字段，不透传其他草稿。
export function reasonFor(action: string, reason = '', evidence = '') {
  // 重新分派只提交原因，改变主意的限制用于终止。
  if (action !== 'TERMINATE' && action !== 'EXCEPTION_RETURN') {
    return reason.includes('\0') ? undefined : reason.trim() || undefined;
  }
  const fact = closingText(reason);
  const basis = closingText(evidence);
  if (!basis || !fact || changeOfMind(fact) || changeOfMind(basis)) return;
  return [fact, basis].join('｜');
}

// 未提供到岗记录时不展示已完成的查验勾选。
export function stepsFor(row: Ticket, arrived: boolean) {
  const reason = disposition(row);
  if (reviewKind(row) || documentType(row) !== 'ENTRY')
    return { keys: ['processing'], current: 0 };
  const keys = ['verify', 'approve', 'arrive'];
  // 发号待核可能发生在审批中，此时不能把审批标为已完成。
  if (reason === 'approval' || row.state !== 'APPROVED')
    return { keys, current: 1 };
  if (!arrived || arrivalLocked(row)) return { keys, current: 2 };
  return { keys: [...keys, 'join'], current: 3 };
}

// 因锁定没送成改期的原入职恢复后必须重新查验。
export function actionLabel(row: Ticket, action: Action) {
  if (!arrivalLocked(row)) return action;
  if (action === 'TERMINATE') return 'endArrival';
  return action === 'RESTORE' ? 'restoreCheck' : action;
}
