import type { Detail, Values } from './issue';
import type { EntryRow } from './list';

// 图 10、12 的办理参数，预览成功后才能确认提交。
import type { PersonnelGroups } from '#/api';

type Approval = Parameters<
  PersonnelGroups['approval']['PreviewPersonnelApproval']
>[0];
type Selection = {
  draftTarget?: Partial<NonNullable<EntryRow['draftTarget']>>;
} & Omit<EntryRow, 'draftTarget'>;
export interface Operation {
  row: EntryRow; // 本次选中行
  action: string; // 行操作
  reason?: string; // 经办说明
  member?: number; // 服务端返回的可接手成员
}
interface Steps {
  preview: (body: Approval) => Promise<{ proof?: string }>; // 预览
  commit: (body: Approval) => Promise<{ state?: string }>; // 受理
}

// 取消和接手都必须有去除空白后的说明。
function invalid(code = 400): never {
  throw Object.assign(new Error('PER_INVALID'), { code });
}

// 采用修订版本。办理登记与指令版本不参加撤回。
export function actionPayload({
  row,
  action,
  reason,
  member,
}: Operation): Approval {
  const { caseId, revisionNo, version: expectedVersion } = row;
  if (!caseId || !revisionNo || !expectedVersion) invalid();
  const key = { caseId, revisionNo, expectedVersion };
  if (action === 'WITHDRAW')
    return { ...key, action, generation: Number(row.generation ?? 0) };
  // 接手执行者与接手目标分别验权。
  const text = reason?.trim();
  if (!text || text.length > 500) invalid();
  if (action === 'CANCEL') return { ...key, action, reason: text };
  if (action !== 'TAKE_OVER' || !member) invalid();
  return { ...key, action: 'TAKEOVER', reason: text, takeoverMemberId: member };
}

// 未确认、预览失效或回执异常时不显示已取消。
export async function approveAction(
  input: Operation,
  confirmed: boolean,
  steps: Steps,
) {
  if (!confirmed) invalid();
  const body = actionPayload(input);
  const { proof } = await steps.preview(body);
  if (!proof) invalid(409);
  const receipt = await steps.commit({ ...body, proof });
  if (body.action === 'CANCEL' && receipt.state !== 'CANCELLED') invalid(409);
  return receipt;
}

// 未发单草稿只接受服务端交付的原定位。
export function deletePayload(row: Selection, confirmed: boolean) {
  if (!row.draftTarget || !confirmed) invalid();
  // 草稿可能还带编辑内容或旧请求号，只保留删除所需的来源和版本。
  const {
    origin,
    sourceKey,
    objectId,
    sourceVersion,
    expectedVersion,
    revisionId,
    revisionNo,
  } = row.draftTarget;
  return {
    origin,
    sourceKey,
    objectId,
    sourceVersion,
    expectedVersion,
    revisionId,
    revisionNo,
    confirm: true,
  };
}

// 重开以原办理登记结束版为依据。
export function refillPayload(row: EntryRow) {
  if (!row.caseId || !row.docketVersion) invalid();
  return { caseId: row.caseId, endVersion: row.docketVersion };
}

// 切换时按请求意图发送，改回本人时不带上一次的原因。
export function switchPayload(
  target: Detail['target'],
  proxy: boolean,
  values: Values,
) {
  if (!target) invalid();
  if (!proxy) return { target, proxy };
  const kind = values.proxyKind;
  const detail = values.proxyDetail?.trim();
  if (
    !kind ||
    !['NO_COMPUTER', 'NO_LOGIN', 'OTHER'].includes(kind) ||
    (kind === 'OTHER' && !detail)
  )
    invalid();
  return { target, proxy, reason: { kind, detail } };
}

// 修改安排重新选岗，未提供不擅自填充。
export function arrangementValues(data: Record<string, string>): Values {
  const { company, store, position, supervisor } = data;
  const { payGroup, exemptReason, probationEnd } = data;
  const employment = data.relation === 'FULL' ? 'FULL_TIME' : data.relation;
  return {
    company,
    store,
    position,
    supervisor,
    payGroup,
    exemptReason,
    probationEnd,
    employment,
    seat: data.seat ?? data.balance,
    start: data.date,
    amount: data.salary,
    noProbation:
      data.noProbation === undefined
        ? employment === 'FULL_TIME' && !probationEnd
        : data.noProbation === 'true',
  };
}

// 仅暂停存疑专号，归属核实与复核由用户管理办理。
export function pauseLogin(
  row: EntryRow,
  latest: { receipt?: string; revisionId?: string; version?: string },
  reason: string,
) {
  const { revisionId, version, receipt } = latest;
  if (
    !row.caseId ||
    !revisionId ||
    !version ||
    !reason.trim() ||
    reason.trim().length > 500
  )
    invalid();
  return {
    action: 'PAUSE',
    caseId: row.caseId,
    revisionId,
    version,
    previous: receipt || '0',
    reason: reason.trim(),
  };
}

// 仅在服务端明确提供 EDIT_JOB 完整安排时开放相应表单项。
export function jobKeys(values: Values) {
  const fields = (Object.keys(values) as (keyof Values)[]).filter(
    (key) => values[key] !== undefined,
  );
  if (values.start) fields.push('probationEnd', 'noProbation');
  if (values.seat) fields.push('exemptReason');
  // 批量导入可以先不选上级，送审前在这里补选。能打开这里的人必须也有权改上级，保存时后端会再查一次。
  if (values.position) fields.push('supervisor');
  return [...new Set(fields)];
}
