<script setup lang="ts">
import type { Values } from './actions';
import type { Employee } from './issue';
import type { Row } from './list';

// 图47、48只允许办理原单当前授权的动作，所有申请均先预览。
import type { VbenFormSchema } from '#/adapter/form';

import { computed, onMounted, ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { personnelFailure, personnelMessage, usePersonnel } from '#/api';
import { OsChange, OsNotice } from '#/components/os';

import EntryFields from '../personnel-entry/entry-fields.vue';
import { takeover } from '../personnel-entry/takeover';
import {
  actionBody,
  changeProblem,
  changes,
  dateActions,
  locationFor,
  resultHint,
} from './actions';
import Assignments from './assignments.vue';
import { t } from './presentation';
import { approvalFlow, queryOnly, voidOnce } from './workflow';

const props = defineProps<{ action: string; employee?: Employee; row: Row }>(); // 获权原单
const emit = defineEmits<{ close: []; done: []; refresh: [] }>(); // 写入后回读
const api = usePersonnel();
const { row, action } = props;
const busy = ref(false); // 本次提交锁
const checking = ref(false); // 只允许回查
const conflict = ref(false); // 过期版本不可覆盖
const error = ref(''); // 安全文字
const values = ref<Values>({});
const fields = ref<InstanceType<typeof EntryFields>>();
const {
  data: members,
  next,
  selectable,
} = takeover(locationFor(row), api.approval.ListReassignmentCandidates);
const date = dateActions.includes(action); // 改日期或延后
const change = changes.includes(action); // 需再次审批
const titleKeys: Record<string, string> = {
  CONFIRM_EXIT: 'confirmTitle',
  RESCHEDULE_EXIT: 'rescheduleTitle',
  CANCEL_EXIT: 'cancelTitle',
  RESTORE_EXIT: 'postponeTitle',
  REVOKE_EXIT: 'revokeTitle',
};
const title = t(titleKeys[action] ?? action, { name: row.employeeName ?? '' });
const review = approvalFlow({
  preview: api.approval.PreviewPersonnelApproval,
  submit: api.approval.ChangePersonnelApproval,
});
const remove = voidOnce(
  api.exit.VoidPersonnelPageRevision,
  api.approval.ReadPersonnelPageCompare,
);
const [Modal, modal] = useVbenModal({
  openAutoFocus: true, // 打开后焦点进到弹窗里
  onConfirm: confirm,
  onBeforeClose: () => !busy.value && !checking.value,
  onOpenChange(open) {
    if (!open) emit('close');
  },
});

// 原因和新日期沿用注册控件内置必填校验。
const newDay: VbenFormSchema = {
  fieldName: 'lastDay',
  component: 'DatePicker',
  rules: 'required',
  label: t('newDay'),
  componentProps: { valueFormat: 'YYYY-MM-DD' },
};
const reason: VbenFormSchema = {
  fieldName: 'reason',
  component: 'Textarea',
  rules: 'required',
  label: t('reason'),
  componentProps: { rows: 3, maxlength: 500 },
};

// 接手和修改申请都保留原因，改期与延后另需日期。
const schema = computed(() => {
  const list: VbenFormSchema[] = [];
  if (date) list.push(newDay);
  if (action === 'TAKE_OVER')
    list.push({
      fieldName: 'member',
      component: 'Select',
      rules: 'selectRequired',
      label: t('member'),
      componentProps: { options: [...members.items] },
    });
  if (change || action === 'TAKE_OVER') list.push(reason);
  // 弹窗比整页表单窄，每个控件独占一行，日期和原因不挤在同一列。
  return list.map((item) => ({ ...item, formItemClass: 'col-span-full' }));
});

// 填了新日期就列出现在和之后，说明办成前仍按原日期。
const dateRows = computed(() => [
  {
    after: values.value.lastDay,
    before: row.effectiveOn,
    label: t('effectiveOn'),
  },
]);

// 只查询原单的获权接手人。
async function candidates() {
  members.loading = true;
  try {
    await next();
  } catch (error_) {
    members.more = true;
    error.value = personnelMessage(error_);
  } finally {
    members.loading = false;
  }
}

// 确认后才删除。其他操作传入当前修订和预览结果。
async function write() {
  if (action === 'DELETE') return remove(row);
  if (checking.value) return review.lookup();
  return review.approve(actionBody(row, action, values.value));
}

// 申请未办成不改原状态。
async function confirm() {
  if (conflict.value) return emit('close');
  if (busy.value) return;
  busy.value = true;
  try {
    if (!checking.value && !(await validate())) return;
    const result = await write();
    const hint = resultHint(result);
    notification.info({ message: t(hint) });
    emit('done');
  } catch (error_) {
    failed(error_);
  } finally {
    busy.value = false;
  }
}

// 内置必填校验后追加公司业务日要求。
async function validate() {
  const checked = await fields.value?.validate();
  if (checked && !checked.valid) return false;
  // 候选续页后再检查当前选择是否仍可区分。
  if (action === 'TAKE_OVER' && !selectable(values.value.member)) return false;
  const problem = changeProblem(row, action, values.value);
  error.value = problem ? t(problem) : '';
  return !problem;
}

// 发生并发冲突回读原单，禁止再次提交旧内容。
function failed(e: unknown) {
  const code = personnelFailure(e);
  conflict.value = code === 409;
  checking.value = queryOnly(
    code,
    action === 'DELETE' || review.sent(),
    checking.value,
  );
  error.value = conflict.value ? t('conflict') : personnelMessage(e);
  if (conflict.value) emit('refresh');
}

// 新打开时只取本单接手候选。
onMounted(() => {
  modal.open();
  if (action === 'TAKE_OVER') void candidates();
});
</script>
<template>
  <Modal
    :title="title"
    :confirm-loading="busy"
    :cancel-text="t(action === 'CANCEL_EXIT' ? 'keep' : 'cancel')"
    :confirm-text="
      t(
        checking
          ? 'QUERY'
          : conflict
            ? 'close'
            : change || action === 'EXIT_REPLACE'
              ? 'SUBMIT'
              : action,
      )
    "
  >
    <p class="mb-3">
      {{ t(date ? 'original' : 'effectiveOn') }} {{ row.effectiveOn }}
    </p>
    <div :inert="checking || busy || conflict">
      <EntryFields
        v-if="schema.length > 0"
        ref="fields"
        :schema="schema"
        :values="{ ...values }"
        @change="Object.assign(values, $event)"
      />
      <p v-if="members.items.some((x) => x.disabled)" role="alert">
        {{ $t('personnelEntry.sameCandidate') }}
      </p>
      <a-button
        v-if="members.more"
        type="link"
        :loading="members.loading"
        @click="candidates"
      >
        {{ t('more') }}
      </a-button>
    </div>
    <OsChange
      v-if="date && values.lastDay"
      class="mt-3"
      :keep="t('fixed')"
      :rows="dateRows"
    />
    <!-- 改期以新日期预览支援截止，获批前保持原截止。 -->
    <Assignments
      v-if="employee && action === 'RESCHEDULE_EXIT' && values.lastDay"
      :employee="employee"
      :day="values.lastDay"
    />
    <p class="my-3">
      {{ t(`${action}_hint`, { day: row.effectiveOn ?? '' }) }}
    </p>
    <p v-if="change">{{ t('restoreTip') }}</p>
    <p v-if="action === 'RESTORE_EXIT' || action === 'REVOKE_EXIT'">
      {{ t('extraTip') }}
    </p>
    <OsNotice v-if="error" class="mt-3" kind="bad">{{ error }}</OsNotice>
  </Modal>
</template>
