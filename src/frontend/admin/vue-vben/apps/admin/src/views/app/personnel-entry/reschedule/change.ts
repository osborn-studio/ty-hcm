// 图18 改期先预览，按原日、目标日和本次查验决定能否送审。
import type { Arrival } from '../arrival/arrival';
import type { EntryRow } from '../list';

import type { PersonnelGroups, PersonnelResult } from '#/api';
import type { Comparison } from '#/views/app/personnel/approval/comparison';
import type { Entry } from '#/views/app/personnel/approval/desk';

import { computed, reactive, ref, shallowRef } from 'vue';

import { personnelFailure, usePersonnel } from '#/api';

import { unresolved, visited } from '../arrival/arrival';
import { invalid, operationGuard } from '../arrival/guard';

type Service = PersonnelGroups['arrival'];
type Preview = {
  noProbation?: boolean; // 无试用期
  originals?: Entry['originals']; // 复核人获准查看的证件
  probationEnd?: string; // 按新日期复核
} & Partial<PersonnelResult<Service['PreviewReschedule']>>;
type Result = {
  entryState?: string; // 原单执行结果
  requestId?: string; // 本人这次提交
} & Partial<PersonnelResult<Service['ReadReschedule']>>;
type State = ReturnType<typeof initial>;
export type Change = ReturnType<typeof useChange>;

// 改期落实后入职仍可能失败，不能混用结果名称。
export function phase(value: string | undefined, change: boolean) {
  const states: Record<string, string> = {
    APPLIED: change ? 'effective' : 'APPLIED',
    BLOCKED: change ? 'blockedChange' : 'BLOCKED',
    READY: change ? 'pendingChange' : 'ready',
    PENDING: change ? 'approving' : 'unknown',
    APPROVING: 'approving',
    SUBMITTED: 'approving',
    RETURNED: 'returned',
    WITHDRAWN: 'withdrawn',
    TERMINATED: change ? 'terminated' : 'CANCELLED',
    CANCELLED: 'CANCELLED',
    APPROVED: 'pendingChange',
  };
  return value && Object.hasOwn(states, value)
    ? (states[value] ?? 'unknown')
    : 'unknown';
}

// 只对照已授予的原入职日和新入职日。
export function changes(
  detail: Comparison,
  key: 'date' | 'probationEnd' = 'date',
) {
  return { before: detail.before?.[key], after: detail.after?.[key] };
}

// 锁期记录的内部定位不参与显示，读不懂的不返回。
function lockSpans(blocks: string[] = []) {
  return blocks.flatMap((block) => {
    const match = /^lock:\d+:(\d{4}-\d{2}-\d{2}):(\d{4}-\d{2}-\d{2})$/.exec(
      block,
    );
    return match ? [{ from: match[1] ?? '', until: match[2] ?? '' }] : [];
  });
}

// 每段起止连成一句，止日不含当天。
export function lockPeriods(blocks?: string[]) {
  return lockSpans(blocks).map(({ from, until }) => `${from} — ${until}`);
}

// 实际到岗日真在锁期内才说这一天被锁，只锁两日之间某一天时说期间被锁。
export function lockCase(blocks: string[] | undefined, day: string) {
  const hit = lockSpans(blocks).some(
    ({ from, until }) => from <= day && day < until,
  );
  return hit ? 'lockedDay' : 'lockedSpan';
}

// 同一个弹窗的日期与说明。
function draft(day: string) {
  return reactive({ day, reason: '', probationEnd: '', explanation: '' });
}

// 按实改期锁定本次已查验的日期。
function initial(row: EntryRow, actual: string) {
  return {
    row,
    actual, // 原批准行和已核日期
    guard: operationGuard(), // 改期命令
    api: usePersonnel(), // 当前办理人
    form: draft(actual), // 改期草稿
    detail: shallowRef<Arrival>({}), // 当前资格
    proposal: shallowRef<Preview>(), // 本次预览
    result: shallowRef<Result>(), // 两次结果
    key: ref(''), // 预览时的日期组合
    shown: ref(false), // 有效期所在原件展示回执
    locked: ref(false), // 已记原单锁期
    submitted: ref(''), // 只查询本次
  };
}

// 预览及提交只取当次批准和目标日期。
function request(state: State) {
  const { caseId, revisionId, effectiveOn } = state.row;
  const { day, probationEnd } = state.form;
  if (!caseId || !revisionId || !day || day === effectiveOn) invalid();
  return { caseId, revisionId, day, probationEnd: probationEnd || undefined };
}

// 两条路径不互相降级，亲验不能借用他人记录。
function valid(state: State) {
  const { detail, actual, form, row } = state;
  const data = detail.value;
  if (data.executionState !== 'READY' || unresolved(data)) return false;
  const actions = data.actions ?? row.actions ?? [];
  if (!actual) return actions.includes('CHANGE_PLAN') && !visited(data);
  return (
    actions.includes('ACTUAL_DATE') &&
    data.state === 'INSPECTED' &&
    data.actualDay === actual &&
    form.day === actual
  );
}

// 每次重新核定权限和办理依据。
async function preview(state: State) {
  state.proposal.value = undefined;
  state.shown.value = false;
  const body = request(state);
  const { arrival } = state.api;
  state.detail.value = await arrival.ReadPersonnelArrival({
    caseId: body.caseId,
  });
  if (!valid(state)) invalid(409);
  const proposal: Preview = await arrival.PreviewReschedule({
    ...body,
    requestId: crypto.randomUUID(),
  });
  if (
    body.day !== state.form.day ||
    body.probationEnd !== (state.form.probationEnd || undefined)
  )
    return;
  applyPreview(state, proposal);
}

// 仅接受当前表单对应的预览。
function applyPreview(state: State, proposal: Preview) {
  // 采用本次返回的试用期末日，后续更改必须重新预览。
  state.form.probationEnd = proposal.noProbation
    ? ''
    : (proposal.probationEnd ?? state.form.probationEnd);
  state.key.value = key(state);
  state.proposal.value = proposal;
}

// 日期变化立即失效，拒绝旧预览和过期的展示回执。
function key(state: State) {
  return JSON.stringify([state.form.day, state.form.probationEnd]);
}

// 原单与原请求回读；批准、改期落地、入职完成分别显示。
async function read(state: State, requestId?: string) {
  const caseId = state.row.caseId;
  const result: Result = await state.api.arrival.ReadReschedule({
    caseId,
    requestId,
  });
  if (
    !result.state ||
    (requestId && result.requestId && result.requestId !== requestId)
  )
    return;
  state.result.value = result;
  state.submitted.value = result.requestId || requestId || '';
  return true;
}

// 受阻需以实际日期和最新原单判定，不能把任意版本冲突解释成锁期。
async function readLock(state: State) {
  const detail = await state.api.arrival.ReadPersonnelArrival({
    caseId: state.row.caseId,
  });
  state.detail.value = detail;
  state.locked.value =
    detail.executionState === 'BLOCKED' && detail.actualDay === state.actual;
  return state.locked.value;
}

// 锁定后服务端返回冲突，需要回读是否已在原单登记。
async function submit(
  state: State,
  body: Parameters<Service['SubmitReschedule']>[0],
) {
  const { requestId } = body;
  state.submitted.value = requestId ?? '';
  try {
    const reply = await state.api.arrival.SubmitReschedule(body);
    state.result.value = { state: reply.state, requestId };
    await read(state, requestId);
  } catch (error) {
    if (
      personnelFailure(error) !== 409 ||
      state.proposal.value?.action !== 'BLOCKED'
    )
      throw error;
    if (!(await readLock(state))) throw error;
  }
  return true;
}

// 不能因改了原因绕过未查询完的结果。
function submission(state: State) {
  const send = state.guard.command<
    { reason: string } & ReturnType<typeof request>,
    boolean
  >(
    (body) => submit(state, body),
    async (id) => {
      if (state.proposal.value?.action === 'BLOCKED' && (await readLock(state)))
        return true;
      return read(state, id);
    },
  );
  return (allowed: boolean) =>
    state.guard.run(async () => {
      const reason = state.form.reason.trim();
      if (!allowed || !reason) invalid();
      await send({ ...request(state), reason });
    });
}

// 核验超时仅重查该日期是否已重核。
async function readExpiry(state: State) {
  await preview(state);
  return state.proposal.value?.action === 'CHECK_EXPIRY' ? undefined : true;
}

// 结论只对应已展示的本次原件和拟入职日，换日期后须重核。
function expiry(state: State) {
  const send = state.guard.command<
    Parameters<Service['RecheckRescheduleExpiry']>[0],
    boolean
  >(
    async (body) => {
      await state.api.arrival.RecheckRescheduleExpiry(body);
      return true;
    },
    () => readExpiry(state),
  );
  return (conclusion: 'CURRENT' | 'EXPIRED') =>
    state.guard.run(async () => {
      const reason = state.form.explanation.trim();
      if (!state.shown.value || !reason || !canCheck(state)) invalid();
      const { caseId, revisionId, day } = request(state);
      await send({ caseId, revisionId, day, reason, conclusion });
      await preview(state);
    });
}

// 仅有核验资格的人显示复核区。
function canCheck(state: State) {
  return (
    state.key.value === key(state) &&
    state.proposal.value?.action === 'CHECK_EXPIRY' &&
    !!state.detail.value.actions?.includes('RECHECK_EXPIRY')
  );
}

// 已提交、已锁定或改过日期的预览一律失效。
function isCurrent(state: State) {
  return (
    state.key.value === key(state) &&
    !state.result.value &&
    !state.locked.value &&
    valid(state)
  );
}

// 单列实际日受阻办理，不能把该动作当作送审成功。
function permissions(state: State) {
  const current = computed(() => isCurrent(state));
  const ready = computed(
    () =>
      current.value &&
      !state.proposal.value?.missing?.length &&
      state.proposal.value?.action === (state.actual ? 'ACTUAL' : 'PLAN'),
  );
  const recordable = computed(
    () =>
      current.value &&
      !!state.actual &&
      state.proposal.value?.action === 'BLOCKED' &&
      !!state.proposal.value.blocks?.length,
  );
  return { current, ready, recordable };
}

// 两个入口共用同一个预览与提交过程。
export function useChange(row: EntryRow, actual = '') {
  const state = initial(row, actual);
  const allowed = permissions(state);
  const send = submission(state);
  return {
    ...state,
    ...allowed,
    check: computed(() => canCheck(state)), // 查看证件并复核
    recheck: expiry(state),
    preview: () => state.guard.reload(() => preview(state)),
    submit: () => send(allowed.ready.value),
    recordLock: () => send(allowed.recordable.value),
    read: () =>
      state.guard.run(() => read(state, state.submitted.value || undefined)),
  };
}
