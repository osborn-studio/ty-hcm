// 连接核验受理与审批预览，弹窗只展示当前单据的业务信息。
import type { View } from './decision';

import { computed, reactive, ref } from 'vue';

import { notification } from 'ant-design-vue';

import { useEntryApproval } from './approval';
import { approvalTarget, preflight } from './checks';
import { classify } from './decision';
import { field, label } from './display';
import { useVerification } from './workflow';

type Intent = 'RETURN' | 'SUBMIT' | 'WITHDRAW';
type Flow = ReturnType<typeof useVerification>;
type Approval = ReturnType<typeof useEntryApproval>;

// 每项只带退回原因，内部核验说明不能进退回弹窗。
function returnRows(flow: Flow) {
  return flow.summary.value.selected.flatMap((row) => {
    const key = row.item ?? '';
    const data = flow.draft.value[key];
    return data?.choice === 'return'
      ? [{ name: field(key), note: data.note }]
      : [];
  });
}

// 同一屏办理期间禁用重复操作。
function flags(flow: Flow, approval: Approval) {
  const busy = computed(
    () => flow.busy.value || flow.saving.value || approval.busy.value,
  );
  const pending = computed(() => flow.pending.value || approval.pending.value);
  const conflict = computed(
    () => flow.conflict.value || approval.conflict.value,
  );
  const blocked = computed(() => busy.value || pending.value || conflict.value);
  const check = computed(() => preflight(flow.view.value ?? {}));
  const errors = computed(() => flow.failure.value || approval.failure.value);
  const rows = computed(() => classify(flow.view.value?.items));
  return { busy, pending, blocked, conflict, check, errors, rows };
}

// 审批前先按单据最新状态完成所有通过项目。
async function prepare(
  flow: Flow,
  approval: Approval,
  action: 'SUBMIT' | 'WITHDRAW',
) {
  if (action === 'SUBMIT') {
    if (!flow.summary.value.submit) return false;
    if (flow.summary.value.selected.length > 0 && !(await flow.save()))
      return false;
    if (!flow.summary.value.submit || flow.conflict.value) return false;
  }
  const view = flow.view.value;
  if (!view || (action === 'SUBMIT' && preflight(view).blocked)) return false;
  const target = approvalTarget(view, action);
  if (!target) return false;
  await approval.prepare(target, view.target?.revisionId);
  return Boolean(approval.preview.value);
}

// 审批中改用详情用途重新核权，撤回后重新进入待核验。
async function completed(flow: Flow, approval: Approval, withdraw: boolean) {
  const id = flow.view.value?.target?.caseId;
  if (!id) return;
  approval.clear();
  notification.success({
    message: label(withdraw ? 'withdrawn' : 'submitted'),
  });
  await flow.load(id, withdraw ? 'VERIFY' : 'DETAIL');
}

// 弹窗关闭不丢失原有核验选择。
function confirmation(flow: Flow, approval: Approval, close: () => void) {
  const intent = ref<Intent>();
  async function request(action: Intent) {
    if (action === 'RETURN' || (await prepare(flow, approval, action)))
      intent.value = action;
  }
  async function confirm() {
    const action = intent.value;
    if (!action) return;
    intent.value = undefined;
    if (action === 'RETURN') {
      if (await flow.sendBack()) {
        notification.success({ message: label('sentBack') });
        close();
      }
    } else if (await approval.confirm())
      await completed(flow, approval, action === 'WITHDRAW');
  }
  return { intent, request, confirm };
}

// 未知结果只查详情，只有审批阶段实际变化才转入下一屏。
function lookup(flow: Flow, approval: Approval) {
  return async () => {
    if (!approval.pending.value) return flow.lookup();
    const stage = await approval.lookup();
    const withdraw = approval.preview.value?.action === 'WITHDRAW';
    if (!stage) return;
    const known = withdraw
      ? stage === 'VERIFY'
      : ['APPROVING', 'PENDING'].includes(stage);
    if (known) await completed(flow, approval, withdraw);
  };
}

// 显示本版仍有效的草稿。更新后的单据需由经办人主动确认。
function conflictRows(flow: Flow) {
  return classify(flow.view.value?.items).editable.flatMap((row) => {
    const key = row.item ?? '';
    const entry = flow.draft.value[key];
    if (!entry?.choice) return [];
    return [
      {
        label: field(key),
        before: flow.view.value?.values?.[key],
        after: label(entry.choice),
      },
    ];
  });
}

// 只有后端下发的动作可以进入下一步。
function controls(flow: Flow, approval: Approval) {
  const can = (key: string) => Boolean(flow.view.value?.actions?.includes(key));
  const returns = computed(() => returnRows(flow));
  const differences = computed(() => conflictRows(flow));
  const save = async () => {
    if ((await flow.save()) && !flow.conflict.value)
      notification.success({ message: label('saved') });
  };
  const accept = async () => {
    if (approval.conflict.value) {
      const id = flow.view.value?.target?.caseId;
      approval.clear();
      if (id) await flow.load(id);
    }
    flow.conflict.value = false;
    flow.failure.value = '';
  };
  return { can, returns, differences, save, accept };
}

// 绑定本次打开的核验抽屉，关闭与切换均销毁保留的数据。
export function useReviewDrawer(close: () => void) {
  const flow = useVerification();
  const approval = useEntryApproval();
  const dialog = confirmation(flow, approval, close);
  const clear = () => {
    dialog.intent.value = undefined;
    flow.clear();
    approval.clear();
  };
  return reactive({
    ...flow,
    ...flags(flow, approval),
    ...dialog,
    ...controls(flow, approval),
    clear,
    query: lookup(flow, approval),
  });
}

// 当前员工、门店岗位和日期仅从本单摘要提取。
export function description(row: View) {
  return [
    row.employeeName,
    row.arrangement?.date,
    row.names?.store,
    row.names?.position,
  ]
    .filter(Boolean)
    .join(' · ');
}
