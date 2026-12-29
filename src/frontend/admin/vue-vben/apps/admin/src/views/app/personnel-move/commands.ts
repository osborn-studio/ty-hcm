import type { Operation } from '../personnel-entry/actions';
import type { Intent } from './intent';
import type { Row } from './list';

// 图41、44只提交获准的动作和本次预览依据，不从日期推断生效。
import type { PersonnelGroups } from '#/api';

import { actionPayload } from '../personnel-entry/actions';
import { actionsFor, firstDraft } from './list';

type Move = PersonnelGroups['move'];
type Approval = PersonnelGroups['approval'];
type Body = Parameters<Approval['PreviewPersonnelApproval']>[0];
export interface Save {
  intent: Intent; // 当前稿
  row?: Row; // 已有原单
}

// 建单按原工作查，改稿只带原单和原修订，不附加期望版本。
export async function saveResult(
  input: { requestId: string } & Save,
  read: Approval['ReadPersonnelPageCompare'],
) {
  const { intent, row, requestId } = input;
  if (row) return revisionResult(row, requestId, 'SAVE', read);
  // 同一次办理只能有一个选中的业务内容。
  const employmentNo = Object.values(intent)[0]?.employmentNo;
  if (!employmentNo) stale();
  const reply = await read({ employmentNo, requestId, resultAction: 'CREATE' });
  return reply.result;
}

// 修改与作废只接纳本次操作对应的同一稿回执，不能借名单消失认定已删除。
export async function revisionResult(
  row: Pick<Row, 'caseId' | 'revisionId' | 'revisionNo'>,
  requestId: string,
  resultAction: 'SAVE' | 'VOID',
  read: Approval['ReadPersonnelPageCompare'],
) {
  const { caseId, revisionId, revisionNo } = row;
  if (!caseId || !revisionId || !revisionNo) stale();
  const query = { caseId, revisionId, revisionNo, requestId, resultAction };
  const { result } = await read(query);
  if (
    result?.caseId === caseId &&
    result.revisionId === revisionId &&
    result.revisionNo === revisionNo &&
    result.state === (resultAction === 'VOID' ? 'VOID' : 'DRAFT')
  )
    return result;
}

// 审批动作只查原签署结果，不带签署依据或再次申请预览。
export async function approvalResult(
  input: Body,
  read: Approval['PreviewPersonnelApproval'],
) {
  const { action, caseId, requestId } = input;
  if (!action || !caseId || !requestId) stale();
  const result = await read({ action, caseId, requestId, resultOnly: true });
  if (result.caseId === caseId && result.resultAction === action) return result;
}

// 定位缺失、原始版本或预览结果不一致，只提示重新核对。
function stale(): never {
  throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
}

// 只带原修订定位，不用工作版本覆盖修订版本。
export function location(row: Row) {
  const { caseId, revisionNo, version: expectedVersion } = row;
  if (!caseId || !revisionNo || !expectedVersion) stale();
  return { caseId, revisionNo, expectedVersion };
}

// 只有未送审的第一份草稿才可丢弃。
export function voidBody(row: Row) {
  if (
    !firstDraft(row) ||
    !row.revisionId ||
    !actionsFor(row).includes('DELETE')
  )
    stale();
  return { ...location(row), revisionId: row.revisionId, confirm: true };
}

// 执行和取消都要带实际指令版本，取消两步分别复验授权。
const commands: Record<string, string> = {
  APPLY: 'DISPATCH',
  REQUEST_CANCEL: 'CANCEL',
  CONFIRM_CANCEL: 'CONFIRM_CANCEL',
  CONTINUE: 'RESTORE',
  BLOCK: 'BLOCK',
};
export function actionBody(operation: Operation): Body {
  const { row, action } = operation;
  if (!actionsFor(row).includes(action)) stale();
  if (['TAKE_OVER', 'WITHDRAW'].includes(action))
    return actionPayload(operation);
  const generation = Number(row.generation ?? 0);
  const target = { ...location(row), generation };
  if (action === 'SUBMIT') return { ...target, action };
  return execution(operation, target);
}

// 只给执行命令传指令版本。
function execution(operation: Operation, target: Body) {
  const { row, action } = operation;
  const command = commands[action];
  if (!command || !row.executionVersion || row.generation === undefined)
    stale();
  const body = {
    ...target,
    action: command,
    executionVersion: row.executionVersion,
  };
  if (!command.endsWith('CANCEL')) return body;
  const reason = operation.reason?.trim();
  if (!reason || reason.length > 500) stale();
  return { ...body, reason };
}

// 预览不携带请求号，未提供依据时不能受理。
export async function prepare(
  body: Body,
  preview: Approval['PreviewPersonnelApproval'],
) {
  const { proof } = await preview(body);
  if (!proof) stale();
  return { ...body, proof };
}

// 同一人试图复核自己的取消由预览和提交两次按自然人拦截。
export async function commit(
  body: Body,
  send: Approval['ChangePersonnelApproval'],
) {
  if (!body.proof) stale();
  return send(body);
}

// 以原记录核验最后一天，不自动修改经办输入。
async function checkEnd(intent: Intent, api: Partial<Move>, requestId: string) {
  const end = intent.assignmentEnd;
  if (!end) return;
  if (!api.PreviewPersonnelAssignmentEnd) stale();
  const check = await api.PreviewPersonnelAssignmentEnd({ ...end, requestId });
  if (
    check.employmentNo !== end.employmentNo ||
    check.segmentNo !== end.segmentNo ||
    check.lastDay !== end.lastDay
  )
    stale();
}

// 保存已有修订时请求号只放进所选内容，外层不传请求号。
function update(row: Row, intent: Intent, requestId: string) {
  if (!row.revisionId) stale();
  const selected = Object.entries(intent);
  const first = selected[0];
  if (!first || selected.length !== 1) stale();
  const [key, content] = first;
  return {
    ...location(row),
    revisionId: row.revisionId,
    [key]: { ...content, requestId },
  };
}

// 四条创建命令和改稿使用同一份获权内容。
export async function save(
  input: { requestId: string } & Save,
  api: Partial<Move>,
) {
  const { intent, requestId, row } = input;
  await checkEnd(intent, api, requestId);
  if (row) {
    if (!api.SavePersonnelPageRevision) stale();
    return api.SavePersonnelPageRevision(update(row, intent, requestId));
  }
  if (intent.move && api.CreatePersonnelMove)
    return api.CreatePersonnelMove({ ...intent.move, requestId });
  if (intent.assignment && api.CreatePersonnelAssignment)
    return api.CreatePersonnelAssignment({ ...intent.assignment, requestId });
  if (intent.assignmentEnd && api.CreatePersonnelAssignmentEnd)
    return api.CreatePersonnelAssignmentEnd({
      ...intent.assignmentEnd,
      requestId,
    });
  if (intent.relation && api.CreatePersonnelRelation)
    return api.CreatePersonnelRelation({ ...intent.relation, requestId });
  return stale();
}
