import type { Job, Pair, Proof, Roster } from './pair';

// 原单受控读取与两阶段送审，明文原件不进入办理记录。
import type { PersonnelResult } from '#/api';

import { decide, needsProof, withTemporary } from './pair';

type Read = Pick<
  Roster,
  'InspectPersonnelRecordPair' | 'ReadPersonnelRecordIdentity'
>;
export type Receipt = Partial<
  PersonnelResult<Roster['OpenPersonnelRecordPair']>
>;
type Identity = Partial<PersonnelResult<Read['ReadPersonnelRecordIdentity']>>;
export interface Context {
  receipt: Receipt; // 原申请
  pair: Pair; // 本次清单
  identity: Identity; // 当次展示回执
}
export interface Choice {
  from: Proof; // 转出方
  to: Proof; // 接收方
  selected: string; // 正确原件方向
  documentKind: string; // 当面种类
  temporaryNumber: string; // 一次性核对
}

// 拒绝使用不完整或过时的读取结果。
function stale(): never {
  throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
}

// 无可用原件时不请求旧号。缺一份也要按两方核实。
export async function inspect(api: Read, receipt: Receipt): Promise<Context> {
  const { caseId, revisionId } = receipt;
  if (!caseId || !revisionId) stale();
  const pair = await api.InspectPersonnelRecordPair({ caseId, revisionId });
  if (!pair.basis || !pair.fromUse || !pair.toUse) stale();
  const available = [pair.fromUse, pair.toUse].includes('AVAILABLE');
  const identity = available
    ? await api.ReadPersonnelRecordIdentity({ caseId, revisionId })
    : {};
  return { pair, identity, receipt };
}

// 只以本次准许核看的正确原件选号。
export function selection({ pair, identity }: Context) {
  if (pair.kind === 'SPLIT') return [];
  const values: string[] = [];
  if (
    pair.fromUse === 'AVAILABLE' &&
    identity.fromIdentity &&
    identity.fromReceipt
  )
    values.push('FROM');
  if (pair.toUse === 'AVAILABLE' && identity.toIdentity && identity.toReceipt)
    values.push('TO');
  return [...values, 'RECORD_ONLY'];
}

// 业务日期为日历日，结束边界不包含当天，不受浏览器时区影响。
export function workPeriod(job: Job, present: string) {
  const start = job.validFrom ?? '';
  if (!job.validUntil) return start ? `${start} ${present}` : '';
  const end = new Date(`${job.validUntil}T00:00:00Z`);
  if (!Number.isFinite(end.getTime())) return start;
  end.setUTCDate(end.getUTCDate() - 1);
  return `${start} – ${end.toISOString().slice(0, 10)}`;
}

type Call = Roster['ReviewPersonnelRecordPair'];
type Action = NonNullable<Parameters<Call>[0]['action']>;

// 审批通用消息中非本操作的字段必须留空。
function action(receipt: Receipt, requestId?: string, proof?: string): Action {
  const { caseId, revisionNo, version, generation } = receipt;
  if (!caseId || !revisionNo || !version || (requestId && !proof)) stale();
  return {
    action: 'SUBMIT',
    caseId,
    revisionNo,
    expectedVersion: version,
    generation,
    requestId,
    proof,
    resultOnly: undefined,
    reason: undefined,
    executionVersion: undefined,
    exitChange: undefined,
    nameDocument: undefined,
    nameSupplements: undefined,
    takeoverMemberId: undefined,
  };
}

// 不把原证件文字、输入框对象或姓名带入送审。
function evidence(context: Context, choice: Choice) {
  const { pair, identity } = context;
  const { from, to, selected } = choice;
  if (!decide(pair, from, to, selected)) stale();
  if (pair.kind === 'MERGE' && !selection(context).includes(selected)) stale();
  return {
    basis: pair.basis,
    items: pair.items,
    selected,
    from: { ...from },
    to: { ...to },
    fromReceipt: identity.fromReceipt,
    toReceipt: identity.toReceipt,
    documentKind: needsProof(pair) ? choice.documentKind : undefined,
  };
}

// 核验失败尚未写入。不要把临时号码和请求正文带入错误。
async function previewPair(call: Call, input: Parameters<Call>[0]) {
  try {
    return await call(input);
  } catch (error) {
    const value = error && typeof error === 'object' ? error : {};
    const code = Reflect.get(value, 'code');
    const reason = Reflect.get(value, 'reason');
    throw Object.assign(new Error('PER_PREVIEW'), {
      code,
      preview: true,
      reason,
    });
  }
}

// 同一次确认先预览后送审。预览失败绝不发写请求。
export function review(
  call: Call,
  context: Context,
  choice: Choice,
  requestId: string,
) {
  return withTemporary(choice, async (input) => {
    const data = Object.assign(input, evidence(context, choice));
    const body = Object.assign(data, { action: action(context.receipt) });
    const preview = await previewPair(call, body);
    // 写入请求与预览分开，两个对象在各自调用结束后都清空。
    return withTemporary(body, async (value) => {
      const submit = action(context.receipt, requestId, preview.proof);
      return call(
        Object.assign(value, evidence(context, choice), { action: submit }),
      );
    });
  });
}
