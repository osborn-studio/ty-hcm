<script setup lang="ts">
import type { Values } from './issue';
// 单据操作统一完成后重读。改账号归属与更换经办分开处理。
import type { EntryRow } from './list';

import { computed, onMounted, ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { personnelFailure, personnelMessage, usePersonnel } from '#/api';
import { PersonnelReason } from '#/views/app/personnel/shared';

import {
  approveAction,
  deletePayload,
  pauseLogin,
  refillPayload,
  switchPayload,
} from './actions';
import EntryFields from './entry-fields.vue';
import { proxyFields } from './issue-schema';
import { label } from './presentation';
import { sendOnce } from './session';
import { takeover } from './takeover';

const props = defineProps<{
  action: string; // 接口允许的动作
  row: EntryRow; // 原单当前版本
}>();
const emit = defineEmits<{ close: []; done: [caseId?: string]; refresh: [] }>();
const api = usePersonnel();
const {
  data: members,
  next,
  selectable,
} = takeover(props.row, api.approval.ListReassignmentCandidates);
const cause = ref<InstanceType<typeof PersonnelReason>>();
const fields = ref<InstanceType<typeof EntryFields>>();
const form = ref<{ member?: number; reason?: string } & Values>({});
const busy = ref(false); // 锁定提交
const conflict = ref(false); // 旧版不可再提交
const checking = ref(false); // 只核对原结果
const commit = sendOnce(api.approval.ChangePersonnelApproval);
const remove = sendOnce(api.entry.VoidPersonnelDraft);
const reopen = sendOnce(api.entry.ReissueEntry);
const pause = sendOnce(api.entry.HandleEntryOwnership);
const needsReason = ['CANCEL', 'PAUSE'].includes(props.action);
const change = sendOnce(api.verify.SwitchEntryProxy);
let replay: (() => Promise<unknown>) | undefined; // 原请求受理
const [Modal, modal] = useVbenModal({
  onConfirm: confirm,
  onBeforeClose: () => !busy.value && !checking.value,
  onOpenChange(open) {
    if (!open) emit('close');
  },
});
// 提示按本次办理动作明确后果。
const title = computed(() =>
  label(props.action === 'TAKE_OVER' ? 'takeConfirm' : props.action, {
    name: props.row.employeeName ?? '',
  }),
);
const hints: Record<string, string> = {
  DELETE: 'deleteHint',
  WITHDRAW: 'withdrawHint',
  REFILL: 'refillHint',
  BY_HR: 'proxySwitch',
  BY_SELF: 'selfHint',
  TAKE_OVER: 'takeHint',
};

// 过时的成员候选不能继续接手，刷新列表后由经办人重新选择。
async function loadMembers() {
  if (members.loading) return;
  members.loading = true;
  try {
    await next();
  } catch (error) {
    conflict.value = personnelFailure(error) === 409;
    if (conflict.value) emit('refresh');
    else {
      members.more = true;
      notification.error({ message: personnelMessage(error) });
    }
  } finally {
    members.loading = false;
  }
}

// 暂停只使用本次读取的归属回执，不能拿办理人交接的版本代替。
async function preparePause(reason: string) {
  const current = await api.entry.HandleEntryOwnership({
    action: 'READ',
    caseId: props.row.caseId,
  });
  const request = pauseLogin(props.row, current, reason);
  return () => pause(request);
}

// 审批动作先预览，再原样确认，有签署证明后才可核对。
function approve(reason?: string) {
  const { row, action } = props;
  return approveAction(
    { row, action, reason, member: form.value.member },
    true,
    {
      preview: api.approval.PreviewPersonnelApproval,
      commit: (body) => {
        replay = () => commit(body);
        return commit(body);
      },
    },
  );
}

// 切换填写人之前只取最新目标。
async function switchFiller() {
  const { target } = await api.verify.ReadEntryVerification({
    caseId: props.row.caseId,
  });
  const body = switchPayload(target, props.action === 'BY_HR', form.value);
  return () => change(body);
}

// 按动作准备请求，核对原受理时不重复准备。
type Command = () => Promise<unknown>;
const commands: Record<string, (reason: string) => Command | Promise<Command>> =
  {
    PAUSE: preparePause,
    DELETE: () => () => remove(deletePayload(props.row, true)),
    REFILL: () => () => reopen(refillPayload(props.row)),
    BY_HR: switchFiller,
    BY_SELF: switchFiller,
  };

// 原请求回查只核对签署完成的请求，不能再次预览或改正文。
async function execute(reason?: string) {
  const { action } = props;
  if (checking.value && replay) return replay();
  const prepare = commands[action];
  if (!prepare) return approve(reason);
  replay = await prepare(reason ?? '');
  return replay();
}

// 核对回执后再通知列表。
function accepted(result: unknown) {
  if (
    props.action === 'CANCEL' &&
    (result as { state?: string })?.state !== 'CANCELLED'
  )
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  checking.value = false;
  notification.success({
    message: label(props.action === 'CANCEL' ? 'cancelledResult' : 'success'),
  });
  emit('done', props.action === 'BY_HR' ? props.row.caseId : undefined);
}

// 只接受已取消回执，切换代录后打开当前单。
async function perform(reason?: string) {
  if (busy.value || conflict.value) return;
  busy.value = true;
  try {
    const result = await execute(reason);
    accepted(result);
  } catch (error) {
    const code = personnelFailure(error);
    checking.value = !!replay && (code === 503 || code === 'network');
    conflict.value = code === 409;
    if (conflict.value) emit('refresh');
    throw error;
  } finally {
    busy.value = false;
  }
}

// 取消原因由共用弹窗校验，失败时保留原稿。
async function cancel(reason: string) {
  if (conflict.value)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  try {
    await perform(reason);
  } catch (error) {
    // 回执未知时改成只读的核对弹窗，不允许重写原因。
    if (!checking.value) throw error;
    cause.value?.close();
    modal.open();
  }
}

// 其他动作确认失败后停留在当前对话框。
async function confirm() {
  if (conflict.value) return emit('close');
  const validation = await fields.value?.validate();
  if (validation && !validation.valid) return;
  // 表单同步后重验选择，回查原结果时不重新选人。
  if (
    props.action === 'TAKE_OVER' &&
    !checking.value &&
    !selectable(form.value.member)
  )
    return;
  try {
    await perform(form.value.reason);
  } catch (error) {
    const message = personnelMessage(error);
    if (message) notification.error({ message });
  }
}

// 接手和切换代录各有独立条件。
const schema = computed(() => {
  if (props.action === 'BY_HR') return proxyFields(form.value);
  if (props.action !== 'TAKE_OVER') return [];
  return [
    {
      component: 'Select' as const,
      fieldName: 'member',
      label: label('takeMember'),
      componentProps: { options: [...members.items] },
      rules: 'selectRequired' as const,
    },
    {
      component: 'Textarea' as const,
      fieldName: 'reason',
      label: label('reason'),
      componentProps: { rows: 4, maxlength: 500 },
      rules: 'required' as const,
    },
  ];
});
onMounted(() => {
  if (props.action === 'TAKE_OVER') void loadMembers();
  if (needsReason) cause.value?.open();
  else modal.open();
});
</script>

<template>
  <PersonnelReason
    v-if="needsReason"
    ref="cause"
    :title="
      label(action === 'PAUSE' ? 'pauseConfirm' : 'cancelConfirm', {
        name: row.employeeName ?? '',
      })
    "
    :consequence="
      label(
        checking
          ? 'checkResult'
          : conflict
            ? 'conflict'
            : action === 'PAUSE'
              ? 'pauseHint'
              : 'cancelHint',
      )
    "
    :save="cancel"
  />
  <Modal
    :title="title"
    :confirm-loading="busy"
    :confirm-text="label(checking ? 'recheck' : conflict ? 'close' : 'ok')"
  >
    <p class="mb-4">
      {{
        label(
          checking
            ? 'checkResult'
            : conflict
              ? 'conflict'
              : (hints[action] ?? 'conflict'),
        )
      }}
    </p>
    <div :inert="checking || busy || conflict">
      <EntryFields
        v-if="schema.length > 0"
        ref="fields"
        :schema="schema"
        :values="form"
        @change="Object.assign(form, $event)"
      />
      <template v-if="action === 'TAKE_OVER' && !conflict">
        <p v-if="members.items.some((x) => x.disabled)" role="alert">
          {{ label('sameCandidate') }}
        </p>
        <p v-if="members.loading">{{ label('loadingMembers') }}</p>
        <button
          v-else-if="members.more"
          type="button"
          class="text-primary"
          @click="loadMembers"
        >
          {{ label('moreMembers') }}
        </button>
        <p v-else-if="members.items.length === 0">
          {{ label('noCandidates') }}
        </p>
      </template>
    </div>
  </Modal>
</template>
