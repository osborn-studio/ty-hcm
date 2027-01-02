// 预览只读，受理绑定原单、审批代次及本次预览凭据。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { ref, shallowRef } from 'vue';

import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  usePersonnel,
} from '#/api';

type Approval = PersonnelGroups['approval'];
type Receipt = PersonnelResult<Approval['ChangePersonnelApproval']>;
export interface ApprovalTarget {
  action: 'REVISE' | 'SUBMIT' | 'WITHDRAW'; // 当前办理动作
  caseId: string; // 原单
  revisionNo: string; // 审批修订序号
  expectedVersion: string; // 审批版本
  generation: number; // 审批代次
}
type Confirmed = { proof: string } & ApprovalTarget; // 仅在当前弹窗中有效
type State = ReturnType<typeof stateOf>;

// 预览和受理结果分离，后者只作回执。
function stateOf() {
  return {
    epoch: ref(0), // 单据切换标记
    preview: shallowRef<Confirmed>(), // 已完成预览的请求
    result: shallowRef<Receipt>(), // 实际受理结果
    busy: ref(false), // 禁止重复点击
    pending: ref(false), // 结果未知
    conflict: ref(false), // 需重新核验
    failure: ref(''), // 已本地化的提示
  };
}

// 切换和失权同步撤销预览。
function reset(state: State) {
  state.epoch.value++;
  state.preview.value = undefined;
  state.result.value = undefined;
  state.busy.value = false;
  state.pending.value = false;
  state.conflict.value = false;
  state.failure.value = '';
}

// 当前审批对象必须与预览所见一致。
function validated(
  input: ApprovalTarget,
  row: Receipt,
  revisionId?: string,
): Confirmed {
  if (
    !row.proof ||
    (revisionId !== undefined && revisionId !== row.revisionId) ||
    row.caseId !== input.caseId ||
    row.version !== input.expectedVersion ||
    row.revisionNo !== input.revisionNo ||
    (row.generation ?? 0) !== input.generation
  ) {
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  }
  return { ...input, proof: row.proof };
}

// 只对写请求标记结果待核，预览和查询失败可以重新读取。
function failed(state: State, error: unknown, writing: boolean) {
  const code = personnelFailure(error);
  if (writing && (code === 503 || code === 'network'))
    state.pending.value = true;
  if (code === 409) {
    state.conflict.value = true;
    state.preview.value = undefined;
  }
  // 没写过就没有结果要核对，只说没读到。
  state.failure.value = personnelMessage(error, writing ? 'unknown' : 'failed');
}

// 老窗口返回的结果不得写入新窗口。
async function execute<T>(
  state: State,
  writing: boolean,
  call: () => Promise<T>,
) {
  const stamp = state.epoch.value;
  state.busy.value = true;
  state.failure.value = '';
  try {
    const result = await call();
    if (state.epoch.value === stamp) return result;
  } catch (error) {
    if (state.epoch.value === stamp) failed(state, error, writing);
  } finally {
    if (state.epoch.value === stamp) state.busy.value = false;
  }
}

// 预览未通过不得打开确认入口。
function prepareAction(state: State, api: Approval) {
  return async (input: ApprovalTarget, revisionId?: string) => {
    if (state.busy.value || state.pending.value || state.conflict.value) return;
    state.preview.value = undefined;
    const result = await execute(state, false, async () => {
      const reply = await api.PreviewPersonnelApproval(input);
      return validated(input, reply, revisionId);
    });
    if (result) state.preview.value = result;
  };
}

// 同一预览的确定失败允许原号重试，未知失败只允许查询。
function confirmAction(state: State, api: Approval) {
  const create = () =>
    personnelCommand<Confirmed, Receipt>(
      (input) => api.ChangePersonnelApproval(input),
      async () => ({ done: false }),
    );
  const tickets = new WeakMap<Confirmed, ReturnType<typeof create>>();
  return async () => {
    const input = state.preview.value;
    if (!input || state.busy.value || state.pending.value) return;
    const send = tickets.get(input) ?? create();
    tickets.set(input, send);
    const receipt = await execute(state, true, () => send(input));
    if (!receipt) return;
    state.result.value = receipt;
    state.preview.value = undefined;
    return receipt;
  };
}

// 回查使用原单详情而非再做一次审批。
function lookupAction(state: State, api: PersonnelGroups['verify']) {
  return async () => {
    const caseId = state.preview.value?.caseId;
    if (!state.pending.value || !caseId || state.busy.value) return;
    const reply = await execute(state, false, () =>
      api.ReadEntryVerification({ caseId, purpose: 'DETAIL' }),
    );
    if (reply?.target?.caseId === caseId) return reply.stage;
  };
}

// 抽屉与所有子弹窗共用本次审批上下文。
export function useEntryApproval() {
  const state = stateOf();
  const clear = () => reset(state);
  const { approval, verify } = usePersonnel(clear);
  return {
    ...state,
    clear,
    prepare: prepareAction(state, approval),
    confirm: confirmAction(state, approval),
    lookup: lookupAction(state, verify),
  };
}
