import type { Ticket } from '../../../personnel/approval/desk';
import type { Action, Pool } from './actions';

// 单据处置只传当前版本及本次确认内容，预览和变更沿用原审批协议。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { personnelCommand, personnelFailure, personnelPaging } from '#/api';

import { target } from '../../../personnel/approval/desk';
import { allowed, documentType, reasonFor } from './actions';
import { reviewKind, reviewOptions } from './reviews';

type Api = PersonnelGroups['approval'];
type ApprovalApi = Pick<
  Api,
  'ChangePersonnelApproval' | 'PreviewPersonnelApproval'
>;
type Receipt = {
  resultAction?: string; // 回查命中的原操作
} & PersonnelResult<Api['ChangePersonnelApproval']>;
export interface Decision {
  action: Action; // 当前处置
  reason?: string; // 事实说明
  evidence?: string; // 核实依据
}
export type Detail = Awaited<ReturnType<typeof loadDetail>>;
export type Page = Awaited<ReturnType<typeof candidates>>;

// 受阻详情仅保留办理所需的非敏感字段。
function fieldsFor(
  row: Partial<PersonnelResult<Api['ReadPersonnelPageCompare']>>,
  data: Record<string, string> = {},
  kind?: string,
) {
  // 原入职按线稿用入职日期，其他单据仍显示生效日期。
  const date = data.date || row.date;
  return {
    employeeName: row.name, // 员工姓名
    staffNo: row.staffNo, // 工号
    relation: data.relation, // 用工类型
    company: data.company, // 公司
    store: data.store, // 门店
    position: data.position || row.position, // 岗位
    ...(kind === 'ENTRY' ? { date } : { effectiveOn: date }), // 业务日期
    payGroup: data.payGroup, // 工资组
    seat: data.seat, // 编制占用
  };
}

// 独立核对仅允许使用当前候选人查询重新核准的动作。
function reviewDetail(row: Ticket) {
  return {
    ticket: { ...row, actions: [] },
    fields: fieldsFor({}),
    records: [],
  };
}

// 当前处置详情重新核实人员回避和能否终止，列表不预授终止资格。
export async function loadDetail(
  api: Pick<Api, 'ReadPersonnelPageCompare'>,
  row: Ticket,
) {
  // 四类独立核对的授权来自名单，禁止打开普通审批详情。
  if (reviewKind(row) && row.actions?.includes('REVIEW_CANDIDATES'))
    return reviewDetail(row);
  const query = { ...target(row), blocked: true };
  const reply = await api.ReadPersonnelPageCompare(query);
  const { comparison } = reply;
  if (!comparison) invalid(409);
  const { actions = [], records = [], kind } = comparison;
  const generation = comparison.generation ?? row.generation;
  // 改期落实后以本次处置详情的整单类型为准。
  const documentKind = kind || documentType(row);
  return {
    ticket: { ...row, actions, generation, documentKind }, // 本次处置对象
    fields: fieldsFor(reply, comparison.after, documentKind), // 已获准字段
    records, // 仅当前范围的办理历史
  };
}

// 新版核对名单在本次回读中下发可用操作。
type CandidateReply = {
  actions?: string[]; // 重新分派或退回
} & PersonnelResult<Api['ListReassignmentCandidates']>;

// 每次翻页重新核验旧池和本步候选，只查不指定人选。
export async function candidates(
  api: Pick<Api, 'ListReassignmentCandidates'>,
  row: Ticket,
  page = 1,
  snapshot?: string,
) {
  if (!row.generation || (page > 1 && !snapshot)) invalid(409);
  const kind = reviewKind(row);
  const reply: CandidateReply = await api.ListReassignmentCandidates({
    ...(kind ? { action: kind } : {}),
    ...target(row),
    generation: row.generation,
    ...personnelPaging({ page, pageSize: 20 }),
    snapshot,
  });
  return candidatePage(row, page, reply);
}

// 名单仅投影获权候选及同类操作。
function candidatePage(row: Ticket, page: number, reply: CandidateReply) {
  const people =
    reply.items?.filter((item) => item.canApprove && item.name) ?? [];
  const total = Number(reply.total ?? 0);
  // 名单异常不能冒充无人，必须重查。
  if (total && people.length === 0) invalid(409);
  const pool: Pool = people.length > 0 ? 'some' : 'none';
  const actions = reviewOptions({ ...row, actions: reply.actions }, pool);
  return { page, people, total, pool, actions, snapshot: reply.snapshot };
}

// 本地失效只使用固定错误分类。
function invalid(code: number): never {
  throw Object.assign(new Error('PER_INVALID'), { code });
}

// 预览不附请求号，终止必须同时具备客观原因及核实依据。
function request(row: Ticket, input: Decision, pool?: Pool) {
  const { action } = input;
  if (!allowed(row, pool).includes(action)) invalid(403);
  const reason = reasonFor(action, input.reason, input.evidence);
  const needsReason = action !== 'RESTORE' && action !== 'SUSPEND';
  // 与服务端按字符计数一致，扩展汉字不按两个字符计算。
  if (needsReason && (!reason || [...reason].length > 500)) invalid(400);
  const execution = action === 'RESTORE' || action === 'TERMINATE';
  if (execution && !row.executionVersion) invalid(409);
  return {
    ...target(row),
    action,
    generation: row.generation, // 当前步骤
    ...(execution ? { executionVersion: row.executionVersion } : {}),
    ...(needsReason ? { reason } : {}),
  };
}

// 重派与无人退回的回执还须核实最终结果，不能用普通审批状态替代。
function matchesReceipt(
  row: Ticket,
  action: Action,
  value: Receipt,
  lookupOnly = false,
) {
  const review = reviewKind(row);
  // 普通确认不要求回传动作，核对确认与原号查询都须核对原动作。
  if (
    (lookupOnly || review) &&
    (value.caseId !== row.caseId || value.resultAction !== action)
  )
    return false;
  return outcome(action, value) !== 'checking';
}

// 查询必须匹配原单和动作，不把单据从列表消失当作成功。
async function lookup(
  api: Pick<Api, 'PreviewPersonnelApproval'>,
  row: Ticket,
  action: Action,
  requestId: string,
) {
  const query = { caseId: row.caseId, action, requestId, resultOnly: true };
  const value: Receipt = await api.PreviewPersonnelApproval(query);
  return matchesReceipt(row, action, value, true)
    ? { done: true as const, value }
    : { done: false as const };
}

// 预览未写入，断线时保留原因和依据，允许重新预览。
export class PreviewFailure extends Error {
  readonly preview = true; // 与写入后的未知结果区分
}

// 只在写调用已送出时进入原号回查。
async function preview(
  api: Pick<Api, 'PreviewPersonnelApproval'>,
  body: ReturnType<typeof request>,
) {
  try {
    const { proof } = await api.PreviewPersonnelApproval(body);
    if (!proof) invalid(409);
    return proof;
  } catch (error) {
    const code = personnelFailure(error);
    if (code === 503 || code === 'network') return new PreviewFailure();
    throw error;
  }
}

// 同一张单据的所有处置共用点击锁和原号，结果未明只回查。
export function resolution(api: ApprovalApi, row: Ticket, pool?: Pool) {
  let action: Action; // 仅在确认已送出后用于回查
  const send = personnelCommand<Decision, PreviewFailure | Receipt>(
    async ({ requestId, ...input }) => {
      const body = request(row, input, pool);
      const proof = await preview(api, body);
      if (proof instanceof PreviewFailure) return proof;
      action = input.action;
      const command = { ...body, proof, requestId };
      const receipt = await api.ChangePersonnelApproval(command);
      // 收到待核回执时同样保留原号，不能因请求成功就允许再次办理。
      if (!matchesReceipt(row, action, receipt)) invalid(503);
      return receipt;
    },
    (id) => lookup(api, row, action, id),
  );
  return checked(send);
}

// 预览失败在写入保护之外报告，避免被误认为结果未明。
function checked(send: (input: Decision) => Promise<PreviewFailure | Receipt>) {
  return async (input: Decision) => {
    const result = await send(input);
    if (result instanceof PreviewFailure) throw result;
    return result;
  };
}

// 仅凭明确回执认定终止，恢复到原步骤不代表入职或异动已经生效。
export function outcome(action: Action, receipt: Partial<Receipt>) {
  if (receipt.execution === 'CHECKING') return 'checking';
  // 独立核对只能重派或退回，不能表示核对已通过。
  if (action.startsWith('REASSIGN_'))
    return receipt.state === 'REASSIGNED' ? 'reassigned' : 'checking';
  if (action.startsWith('RETURN_'))
    return receipt.state === 'RETURNED' ? 'returned' : 'checking';
  if (action === 'TERMINATE')
    return receipt.execution === 'TERMINATED' ? 'terminated' : 'checking';
  if (action === 'EXCEPTION_RETURN')
    return receipt.state === 'RETURNED' ? 'terminated' : 'checking';
  if (action !== 'RESTORE') return 'received';
  if (receipt.execution === 'BLOCKED') return 'stillBlocked';
  return receipt.execution === 'READY' ? 'restored' : 'received';
}
