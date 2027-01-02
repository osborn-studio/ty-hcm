// 图18 读取、报到、查验与正式入职，保留每一步独立的版本和受理。
import type { EntryRow } from '../list';
import type { Arrival } from './arrival';

import type { Entry } from '#/views/app/personnel/approval/desk';

import { computed, reactive, ref, shallowRef } from 'vue';

import { usePersonnel } from '#/api';

import { arrivalStage, choices, inspectable, signedVisit } from './arrival';
import { invalid, operationGuard } from './guard';

type State = ReturnType<typeof initial>;
type Action = 'DISPATCH' | 'NO_SHOW';
type Api = ReturnType<typeof usePersonnel>;
type Approval = Parameters<Api['approval']['ChangePersonnelApproval']>[0];
type Reply = Awaited<ReturnType<Api['approval']['ChangePersonnelApproval']>>;
export type Flow = ReturnType<typeof useArrival>;

// 本单草稿只在当前弹窗使用。
function initial(row: EntryRow) {
  return {
    row, // 列表原单
    api: usePersonnel(), // 获权调用组
    photoRequests: ref(0), // 当前查验窗口在途的原件读取与展示回执
    guard: operationGuard(), // 当前命令
    form: reactive({ day: '', source: '', matched: false }), // 现场填写
    view: shallowRef<Entry>({}), // 到岗专用投影
    detail: shallowRef<Arrival>({}), // 报到事实
    result: ref(''), // 入职结果
    submitted: ref(''), // 已受理操作的回查凭据
    receipt: shallowRef<{ confirmedBy?: string; releasedSeats?: boolean }>({}), // 未入职回查
    action: ref<Action>(), // 正式操作
    inspected: ref(false), // 本次现场查验已受理
    loaded: ref(false), // 本单首次读取
  };
}

// 版本和事实同时回读，执行窗口关闭时先失效原件。
async function refresh(state: State) {
  const caseId = state.row.caseId;
  if (!caseId) invalid();
  const detail = await state.api.arrival.ReadPersonnelArrival({ caseId });
  if (detail.caseId !== caseId || !detail.version) invalid(409);
  state.detail.value = detail;
  if (!inspectable(state.row, detail)) state.view.value = {};
  return state.detail.value;
}

// 查验资料必须属于原行修订及刚读出的原单版本，不能混用审批或执行版本。
function validateVisit(row: EntryRow, detail: Arrival, view: Entry) {
  const target = view.target;
  if (
    !arrivalStage(view.stage) ||
    !row.revisionId ||
    target?.caseId !== row.caseId ||
    target?.revisionId !== row.revisionId ||
    target.version !== detail.version
  )
    invalid(409);
}

// 仅查验人读取证件，未入职或经办核实不能借用查验资料。
async function load(state: State) {
  state.view.value = {};
  state.inspected.value = false;
  const detail = await refresh(state);
  // 关窗前已受理的本人亲验直接沿用，勾选仍须重新确认。
  state.inspected.value = signedVisit(detail);
  const caseId = state.row.caseId;
  if (inspectable(state.row, detail)) {
    const view = await state.api.verify.ReadEntryVerification({
      caseId,
      purpose: 'ARRIVAL',
    });
    validateVisit(state.row, detail, view);
    state.view.value = view;
  }
  // 重读时保留未受理输入，重新勾选本人查验。
  state.form.matched = false;
  state.form.day =
    detail.actualDay || state.form.day || state.row.effectiveOn || '';
  state.loaded.value = true;
}

// 亲验已经把原单转为受阻，不再使用原件。
function acceptFact(state: State, receipt: unknown) {
  if (
    receipt &&
    typeof receipt === 'object' &&
    'issue' in receipt &&
    receipt.issue === 'PER_PERIOD_LOCK'
  ) {
    state.result.value = 'LOCKED';
    state.view.value = {};
  }
}

// 命令只认当前用户同一受理的事实。
export function factCommand<T extends object>(
  state: State,
  send: (body: { requestId: string } & T) => Promise<unknown>,
) {
  return state.guard.command<T, boolean>(
    async (body) => {
      acceptFact(state, await send(body));
      return true;
    },
    async (id) => {
      const detail = await refresh(state);
      const found = detail.facts?.find((fact) => fact.requestId === id);
      if (found?.kind === 'INSPECT')
        state.inspected.value = detail.state === 'INSPECTED';
      return found ? true : undefined;
    },
  );
}

// 按当前原单版本记实到或亲验。
export function factTarget(state: State) {
  const { caseId, version: expectedVersion } = state.detail.value;
  if (!caseId || !expectedVersion) invalid(409);
  return { caseId, expectedVersion };
}

// 报到同事务登记出勤交接，改期受阻也保留。
export function reporting(state: State) {
  const send = factCommand(state, state.api.arrival.ReportPersonnelArrival);
  return async () => {
    const { day: actualDay, source } = state.form;
    const sourceRef = source.trim();
    if (!actualDay || !sourceRef) invalid();
    await send({ ...factTarget(state), actualDay, sourceRef });
    await refresh(state);
  };
}

// 已来过不得再报，新查验始终引用实际记录。
function inspection(state: State) {
  const report = reporting(state);
  const send = factCommand(state, state.api.arrival.InspectPersonnelArrival);
  return async () => {
    if (!state.detail.value.actualDay) await report();
    const detail = state.detail.value;
    const arrivalId = detail.facts?.find((item) => item.kind === 'REPORT')?.id;
    if (!arrivalId || detail.actualDay !== state.form.day) invalid(409);
    // 已完成的本次亲验不因后续预览重试而再次写入。
    if (state.inspected.value) return;
    const evidence = { personSeen: true, originalSeen: true, match: true };
    await send({ ...factTarget(state), arrivalId, ...evidence });
    if (state.result.value === 'LOCKED') return;
    const latest = await refresh(state);
    state.inspected.value = latest.state === 'INSPECTED';
    if (!state.inspected.value) invalid(409);
  };
}

// 入职和未入职只读取本人该次执行结果，原件随执行立即关闭。
async function outcome(state: State, requestId: string) {
  const request = { caseId: state.row.caseId, requestId, resultOnly: true };
  const reply: { confirmedBy?: string; releasedSeats?: boolean } & Arrival =
    await state.api.arrival.ReadPersonnelArrival(request);
  const status = reply.executionState;
  if (!status || ['CHECKING', 'READY', 'UNKNOWN'].includes(status)) return;
  state.receipt.value = reply;
  state.result.value =
    state.action.value === 'NO_SHOW' && status === 'TERMINATED'
      ? 'CANCELLED'
      : status;
  return true;
}

// 正式受理前重新取签署依据。
async function signed(state: State, body: Approval) {
  const { proof } = await state.api.approval.PreviewPersonnelApproval(body);
  if (!proof) invalid(409);
  return proof;
}

// 未取得最终结果时只允许查询。
function finish(state: State, receipt: { execution?: string; state?: string }) {
  const status =
    receipt.state === 'CANCELLED' ? 'CANCELLED' : receipt.execution;
  if (!status || ['CHECKING', 'READY', 'UNKNOWN'].includes(status))
    invalid(503);
  state.view.value = {};
  state.result.value = status;
  return true;
}

// 已受理却没有结果时，按原单核实有没有生效，不再发起第二次到岗。
function verification(state: State) {
  let target: Approval | undefined; // 本次受理对应的核实内容
  let requestId = ''; // 核实的请求号，重试不换号
  return {
    // 没有回执时办理可能还在进行，不能核实，只读结果。
    keep(body: Approval, { execution, executionVersion }: Reply) {
      const unknown = execution === 'CHECKING' && !!executionVersion;
      target = unknown
        ? { ...body, action: 'CHECK', executionVersion }
        : undefined;
      // 预览不能带请求号。
      delete target?.requestId;
      requestId = crypto.randomUUID();
    },
    // 先读结果，仍未明才核实，核实后以该次到岗的结果为准。
    async read(id: string) {
      const found = await outcome(state, id);
      if (found || !target) return found;
      const proof = await signed(state, target);
      const body = { ...target, requestId, proof };
      await state.api.approval.ChangePersonnelApproval(body);
      return outcome(state, id);
    },
  };
}

// 预览后沿用批准版本和指令版本，不将到岗事实版本当作审批版本。
function execution(state: State) {
  let proof: string; // 本次预览凭证不参与判断业务正文是否改变
  const verify = verification(state);
  const submit = state.guard.command<Approval, boolean>(async (body) => {
    state.submitted.value = body.requestId;
    const api = state.api.approval;
    const reply = await api.ChangePersonnelApproval({ ...body, proof });
    verify.keep(body, reply);
    return finish(state, reply);
  }, verify.read);
  return async (body: Approval) => {
    state.action.value = body.action === 'NO_SHOW' ? 'NO_SHOW' : 'DISPATCH';
    proof = await signed(state, body);
    await submit(body);
  };
}

// 正式执行必须有明确的原指令版本。
function approval(row: EntryRow, action: Action, reason?: string) {
  const {
    caseId,
    version: expectedVersion,
    revisionNo,
    executionVersion,
  } = row;
  if (!caseId || !revisionNo || !expectedVersion || !executionVersion)
    invalid(409);
  return {
    caseId,
    revisionNo,
    expectedVersion,
    executionVersion,
    action,
    reason,
    generation: Number(row.generation ?? 0),
  };
}

// 结果未明、冲突或已经办结的窗口不再提供查验。
function options(state: State) {
  return computed(() => {
    const { guard, form, detail, row, result, view } = state;
    const hidden = guard.pending.value || guard.conflict.value || result.value;
    return choices(row, hidden ? {} : view.value, hidden ? {} : detail.value, {
      ...form,
      // 报到会递增单据版本，先让在途查阅落账。现场查验仍须人工勾选。
      matched: form.matched && !state.photoRequests.value,
      today: detail.value.businessDay,
    });
  });
}

// 实际日期不同，亲验后只转改期，不先执行入职。
function confirmation(state: State, available: ReturnType<typeof options>) {
  const inspect = inspection(state);
  const submit = execution(state);
  return {
    confirm: () =>
      state.guard.run(async () => {
        if (!available.value.arrive && !available.value.change) invalid();
        await inspect();
        if (!available.value.arrive) return;
        await submit(approval(state.row, 'DISPATCH'));
      }),
    absent: (text: string) =>
      state.guard.run(async () => {
        if (!available.value.absent || !text.trim()) invalid();
        await submit(approval(state.row, 'NO_SHOW', text.trim()));
        await outcome(state, state.submitted.value);
      }),
  };
}

// 只在网络请求未结束时暂缓报到，未提供电子照片不影响现场查验。
function trackOriginal(state: State) {
  return async <T>(request: () => Promise<T>) => {
    state.photoRequests.value++;
    try {
      return await request();
    } finally {
      state.photoRequests.value--;
    }
  };
}

// 入职列表每次打开新建一个窗口。
export function useArrival(row: EntryRow) {
  const state = initial(row);
  const available = options(state);
  return {
    ...state,
    options: available,
    trackPhoto: trackOriginal(state),
    ...confirmation(state, available),
    load: () => state.guard.reload(() => load(state)),
    refresh: () => refresh(state),
  };
}
