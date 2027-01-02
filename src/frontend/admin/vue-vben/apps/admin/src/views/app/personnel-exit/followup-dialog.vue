<script setup lang="ts">
import type { Evidence, Task } from './followup';

// 图47逐项补记、完成、更正、改派或核对。说明随本次命令提交。
import type { VbenFormSchema } from '#/adapter/form';

import { computed, onMounted, ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';

import {
  personnelFailure,
  personnelLabel,
  personnelMessage,
  usePersonnel,
} from '#/api';
import { OsNotice } from '#/components/os';

import EntryFields from '../personnel-entry/entry-fields.vue';
import { sendOnce } from '../personnel-entry/session';
import { followupActions, results, sendFollowup, terminal } from './followup';
import { t } from './presentation';
import { queryOnly } from './workflow';

const props = defineProps<{ name?: string; task: Task }>(); // 当前获权事项
const emit = defineEmits<{ close: []; done: [] }>(); // 写入后重新取原单
const api = usePersonnel();
const { item, action } = props.task;
const busy = ref(false); // 提交锁
const checking = ref(false); // 回查锁
const failed = ref(false); // 必须重读的冲突
const error = ref('');
const fields = ref<InstanceType<typeof EntryFields>>();
const values = ref<{ completed?: boolean } & Evidence>({ completed: true });
const canNote = action === 'CLOSE' && followupActions(item).includes('NOTE');
const title = item.title || personnelLabel('item', item.kind ?? '');
type Submit = { operation: string } & Evidence;
const send = sendOnce<Submit, Awaited<ReturnType<typeof sendFollowup>>>(
  (input: { operation: string; requestId: string } & Evidence) => {
    const { operation, ...body } = input;
    return sendFollowup(api.exit, { ...props.task, action: operation }, body);
  },
);
const [Modal, modal] = useVbenModal({
  openAutoFocus: true, // 打开后焦点进到弹窗里
  onConfirm: save,
  onBeforeClose: () => !busy.value && !checking.value,
  onOpenChange(open) {
    if (!open) emit('close');
  },
});

// 仅列出获权的改派候选。
const candidates = (item.candidates ?? []).flatMap((x) =>
  x.name && x.memberId ? [{ label: x.name, value: x.memberId }] : [],
);
const outcomes = results.map((value) => ({
  value,
  label: personnelLabel('handover', value),
}));

// 单行说明与回执依据都必须由经办填写。
function text(fieldName: string, label = fieldName): VbenFormSchema {
  return {
    fieldName,
    label: t(label),
    component: 'Input',
    componentProps: { maxlength: 128 },
    rules: 'required',
  };
}

// 只有可以补记的未完成项提供双向选择。
const completion: VbenFormSchema = {
  component: 'RadioGroup',
  fieldName: 'completed',
  label: t('completed'),
  componentProps: {
    options: [
      { label: t('done'), value: true },
      { label: t('open'), value: false },
    ],
  },
};

// 人工结果与改派负责人使用各自候选。
const owner: VbenFormSchema = {
  component: 'Select',
  fieldName: 'ownerMemberId',
  label: t('newOwner'),
  componentProps: { options: candidates },
  rules: 'selectRequired',
};
const result: VbenFormSchema = {
  component: 'Select',
  fieldName: 'result',
  label: t('result'),
  componentProps: { options: outcomes },
  rules: 'selectRequired',
};

// 不同办理动作只显示对应字段。
const schema = computed(() => {
  const list: VbenFormSchema[] = [];
  if (canNote) list.push(completion);
  if (action === 'REASSIGN') list.push(owner);
  if (action === 'CORRECT' && item.routing !== 'MANUAL')
    list.push(text('differenceRef', 'difference'));
  if (action === 'MANUAL_RESULT') {
    list.push(result);
    if (terminal(values.value.result))
      list.push(text('receiptKey'), text('receiptRef'));
  }
  list.push(text('proofRef'));
  return list;
});

// 未知结果只能查原命令，版本已变先回读原项。
function failure(reason: unknown) {
  const code = personnelFailure(reason);
  checking.value = queryOnly(code, true, checking.value);
  failed.value = code === 409;
  error.value = code === 400 ? t('itemMissing') : personnelMessage(reason);
}

// 选择未完成时仅补记，不修改原核对结果。
async function save() {
  if (failed.value) return emit('done');
  if (busy.value) return;
  busy.value = true;
  try {
    const checked = checking.value
      ? { valid: true }
      : await fields.value?.validate();
    if (!checked?.valid) return;
    const operation = canNote && !values.value.completed ? 'NOTE' : action;
    await send({ ...values.value, operation });
    emit('done');
  } catch (error_) {
    failure(error_);
  } finally {
    busy.value = false;
  }
}
onMounted(() => modal.open());
</script>
<template>
  <Modal
    class="w-[620px] max-w-full"
    :title="[name, title, t(action)].filter(Boolean).join(' · ')"
    :confirm-text="t(checking ? 'QUERY' : failed ? 'latest' : 'save')"
    :confirm-loading="busy"
  >
    <p v-if="item.ownerName" class="mb-3">
      {{ t('responsible') }} {{ item.ownerName }}
    </p>
    <div :inert="checking || failed || busy">
      <EntryFields
        single-column
        ref="fields"
        :schema="schema"
        :values="{ ...values }"
        @change="Object.assign(values, $event)"
      />
    </div>
    <!-- 状态提示以动作区分，不暗示外部已结算。 -->
    <p v-if="action === 'CORRECT'">{{ t('correctHint') }}</p>
    <p v-if="action === 'CLOSE'">{{ t('closeHint') }}</p>
    <p v-if="action.startsWith('MANUAL')">{{ t('manualHint') }}</p>
    <OsNotice v-if="error" class="mt-3" kind="bad">{{ error }}</OsNotice>
  </Modal>
</template>
