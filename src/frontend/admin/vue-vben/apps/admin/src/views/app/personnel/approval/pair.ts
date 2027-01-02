import type { Ticket } from './desk';

// 合并与撤销合并走双侧核对协议，通用退回仍走审批命令。
import type { PersonnelGroups } from '#/api';

import { target } from './desk';

type Review = PersonnelGroups['roster']['ReviewPersonnelRecordPair'];
type Request = Parameters<Review>[0];
export type Side = Partial<NonNullable<Request['from']>>;
export type Pair = {
  from: Side; // 转出档案
  fromUse?: string; // 原件用途
  to: Side; // 保留档案
  toUse?: string; // 原件用途
} & Omit<Request, 'action' | 'from' | 'to'>;

// 换过工资卡再拆开时，只取本侧将用哪张的结论，不含卡号。
export function splitCard(pair: Pair, number?: string) {
  if (!number) return;
  return pair.items?.find(
    (item) => item.category === 'CARD' && item.recipient === number,
  )?.reference;
}

// 有一份无可用原件就要两份独立核实关联依据。
export function needsProof(pair: Pair) {
  return pair.fromUse !== 'AVAILABLE' || pair.toUse !== 'AVAILABLE';
}

// 分份确认，缺件或变更的证明不能省略。
export function pairReady(pair: Pair) {
  if (!pair.basis || !pair.from.verified || !pair.to.verified) return false;
  if (pair.fromUse === 'AVAILABLE' && !pair.fromReceipt) return false;
  if (pair.toUse === 'AVAILABLE' && !pair.toReceipt) return false;
  if (!needsProof(pair)) return true;
  if (!pair.documentKind || !pair.temporaryNumber?.trim()) return false;
  return [pair.from, pair.to].every(
    (side) =>
      side.history && side.register && (!side.changed || side.changeProof),
  );
}

// 显式提交逐份结论，不推测号码正确与否。
function conclusion(side: Side) {
  return {
    verified: side.verified,
    history: side.history,
    register: side.register,
    linkProof: side.linkProof,
    changed: side.changed,
    changeProof: side.changeProof,
    correct: side.correct,
  };
}

// 只提交审核清单和独立核对凭据，不复制用途和人员信息。
function pairRequest(pair: Pair) {
  return {
    basis: pair.basis,
    items: pair.items,
    selected: pair.selected,
    documentKind: pair.documentKind,
    temporaryNumber: pair.temporaryNumber,
    fromReceipt: pair.fromReceipt,
    toReceipt: pair.toReceipt,
    from: conclusion(pair.from),
    to: conclusion(pair.to),
  };
}

// 预览与确认均核对归属清单，只有写请求带请求号。
export async function reviewPair(
  send: Review,
  row: Ticket,
  pair: Pair,
  requestId: string,
) {
  if (!pairReady(pair) || !row.actions?.includes('APPROVE'))
    throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  const input = pairRequest(pair);
  // 生成客户端要求嵌套对象的可省略键，预览时必须省略请求号和依据。
  const action = {
    ...target(row),
    generation: row.generation,
    action: 'APPROVE',
  } as NonNullable<Request['action']>;
  const { proof } = await send({ ...input, action });
  if (!proof) throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return send({ ...input, action: { ...action, proof, requestId } });
}
