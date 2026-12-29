// 独立核对由候选名单重验处置授权，不能复用审批人动作。
import type { Ticket } from '../../../personnel/approval/desk';
import type { Pool } from './actions';

// 自动分派的原工号和启用名单仅支持无人时退回。
const returns = {
  NAME: 'RETURN_NAME', // 同名
  CARD: 'RETURN_CARD', // 工资卡
  OLD_STAFF: 'RETURN_OLD_STAFF', // 原工号
  OPENING: 'RETURN_OPENING', // 启用名单
} as const;

type Kind = keyof typeof returns;
export type ReviewAction =
  | 'REASSIGN_CARD'
  | 'REASSIGN_NAME'
  | (typeof returns)[Kind];

// 核对重派和审批重派使用不同的查询参数。
export function reviewKind(row: Ticket) {
  const kind = row.kind ?? '';
  if (Object.hasOwn(returns, kind)) return kind as Kind;
}

// 有合格人只能重派，没有合格人仅按明确退回授权办理。
export function reviewOptions(row: Ticket, pool?: Pool): ReviewAction[] {
  const kind = reviewKind(row);
  if (!kind || !pool) return [];
  const action = pool === 'none' ? returns[kind] : reassign(kind);
  return action && row.actions?.includes(action) ? [action] : [];
}

// 名单和原工号有合格人时自动进入核对，不生成手工按钮。
function reassign(kind: Kind) {
  if (kind === 'NAME') return 'REASSIGN_NAME';
  if (kind === 'CARD') return 'REASSIGN_CARD';
}

// 只对动态核对队列提示自动进入，其他核对须等待获权重派。
export function reviewHint(row: Ticket, pool: Pool) {
  if (pool === 'none') return 'paused';
  const kind = reviewKind(row);
  if (kind === 'OLD_STAFF' || kind === 'OPENING') return 'automatic';
}
