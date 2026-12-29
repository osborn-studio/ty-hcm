<script setup lang="ts">
// 图46、47离职办理。以保存后的修订为准，预览和提交失败都保留当前输入。
import type { Choice } from '../personnel-entry/presentation';
import type { Draft, Employee } from './issue';
import type { Row } from './list';

import { computed, ref, shallowRef } from 'vue';
import { useRouter } from 'vue-router';

import { Page, useVbenModal } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  personnelFailure,
  personnelLabel,
  personnelMessage,
  usePersonnel,
} from '#/api';
import { PersonnelTag } from '#/views/app/personnel/shared';

import Assignments from './assignments.vue';
import Checklist from './checklist.vue';
import { copyDraft, sameDraft } from './draft';
import { employeeLabel, visibleJob } from './employee';
import EmployeePicker from './employee-picker.vue';
import { draftBody, issueProblem, reasons } from './issue';
import { t } from './presentation';
import { draftWorkflow } from './workflow';

const props = defineProps<{
  initial?: string; // 花名册行键
  row?: Row; // 获权原单
  original?: Draft; // 已存内容
  person?: Employee; // 同一工作
  owners?: Choice[]; // 交接候选
}>();
const emit = defineEmits<{
  close: [];
  refresh: [];
  latest: [row?: Row];
  employee: [employee?: Employee];
}>(); // 关闭与回读
const api = usePersonnel();
const router = useRouter();
const employee = shallowRef(props.person); // 已选工作
const data = ref(copyDraft(props.original)); // 当前输入
const saved = ref(copyDraft(props.original)); // 已保存稿
const target = shallowRef(props.row); // 原单或新建单
const job = computed(() => visibleJob(employee.value ?? {}));
const dirty = computed(() => !sameDraft(saved.value, data.value));
const unfinished = computed(
  () => data.value.handovers.filter((x) => !x.completed).length,
);
const busy = ref(false); // 防连点
const checking = ref(false); // 只查原结果
const conflict = ref(false); // 旧稿不能覆盖新版
const error = ref(''); // 失败提示
let submitting = false; // 回查原动作
const workflow = draftWorkflow(
  {
    issue: api.exit.IssuePersonnelExit,
    save: api.exit.SavePersonnelPageRevision,
    preview: api.approval.PreviewPersonnelApproval,
    submit: api.approval.ChangePersonnelApproval,
  },
  props.row,
  props.person && props.original
    ? draftBody(props.person, props.original)
    : undefined,
);

// 分三列填写员工、末日和原因，说明独占一行。
const [Form, form] = useVbenForm({
  commonConfig: { labelWidth: 110, componentProps: { class: 'w-full' } },
  wrapperClass: 'grid-cols-1 gap-x-6 xl:grid-cols-3',
  showDefaultActions: false,
  handleValuesChange: sync,
  schema: [
    {
      fieldName: 'employee',
      component: 'Select',
      label: t('employee'),
      rules: 'selectRequired',
      defaultValue: props.person?.employmentNo,
    },
    {
      fieldName: 'lastDay',
      component: 'DatePicker',
      label: t('effectiveOn'),
      rules: 'required',
      defaultValue: data.value.lastDay || undefined,
      componentProps: { valueFormat: 'YYYY-MM-DD' },
      description: t('dateTip'),
    },
    {
      fieldName: 'reason',
      component: 'Select',
      label: t('exitReason'),
      rules: 'selectRequired',
      defaultValue: data.value.reason || undefined,
      componentProps: {
        options: reasons.map((value) => ({
          label: personnelLabel('exitReason', value),
          value,
        })),
      },
    },
    {
      fieldName: 'explanation',
      component: 'Textarea',
      label: t('explanation'),
      rules: 'required',
      defaultValue: data.value.explanation,
      formItemClass: 'col-span-full mb-0',
      componentProps: { rows: 3, maxlength: 500 },
    },
  ],
});
const [Confirm, confirm] = useVbenModal({
  onConfirm: () => run(true),
  onBeforeClose: () => !busy.value,
});
const [Discard, discard] = useVbenModal({ onConfirm: () => emit('close') });

// 保留交接事项，单独更新表单字段。
function sync(values: Record<string, unknown>) {
  for (const key of ['reason', 'explanation', 'lastDay'] as const) {
    data.value[key] = String(values[key] ?? '');
  }
}

// 换人不保留原员工的原因和事项。
async function select(value?: Employee) {
  if (employee.value) {
    data.value = copyDraft();
    await form.resetForm();
  }
  employee.value = value;
  emit('employee', value);
  await form.setFieldValue('employee', value?.employmentNo);
}

// 确认前读回最新输入。补办日期按公司锁期和最近变动核实。
async function prepare(submit: boolean) {
  if (busy.value || checking.value || conflict.value) return;
  if (!(await form.validate()).valid || !employee.value) return;
  sync(await form.getValues());
  const problem = issueProblem(employee.value, data.value);
  if (problem) {
    error.value = t(problem);
    return;
  }
  error.value = '';
  if (submit) confirm.open();
  else await run(false);
}

// 已建稿以后只修改同一份单据。
async function write(submit: boolean) {
  if (!employee.value) return;
  submitting = false;
  await workflow.save(draftBody(employee.value, data.value));
  markSaved();
  if (!submit) return;
  submitting = true;
  await workflow.submit();
}

// 掌握保存回执后锁定已完成交接和原工作。
function markSaved() {
  target.value = workflow.current();
  saved.value = copyDraft(data.value);
  emit('refresh');
}

// 核对结果与提交共用处理，查到建稿成功不会自动送审。
async function run(submit: boolean) {
  if (busy.value) return;
  busy.value = true;
  try {
    if (checking.value) {
      await workflow.lookup();
      if (!submitting) markSaved();
    } else await write(submit);
    checking.value = false;
    error.value = '';
    if (submitting) emit('close');
    else notification.success({ message: t('saved') });
  } catch (e) {
    failed(e);
  } finally {
    busy.value = false;
    confirm.close();
  }
}

// 版本失效时先看最新内容，超时只提供原号核对。
function failed(e: unknown) {
  const code = personnelFailure(e);
  checking.value = workflow.sent() && (code === 'network' || code === 503);
  conflict.value = code === 409;
  error.value = conflict.value ? t('conflict') : personnelMessage(e);
}

// 返回时提醒尚未保存的输入。
async function close() {
  sync(await form.getValues());
  if (dirty.value) discard.open();
  else emit('close');
}
</script>
<template>
  <Page auto-content-height content-class="flex flex-col gap-3 overflow-auto">
    <section class="bg-card flex items-center gap-3 rounded-md p-3">
      <a-button type="link" :disabled="busy || checking" @click="close"
        >‹ {{ t('return') }}</a-button
      >
      <a-divider type="vertical" /><strong>{{ t('start') }}</strong
      ><PersonnelTag value="DRAFT" />
    </section>
    <div :inert="checking || busy || conflict" class="flex flex-col gap-3">
      <a-card :title="t('info')">
        <Form>
          <template #employee>
            <EmployeePicker
              :initial="initial"
              :locked="!!target"
              :employee="employee"
              class="w-full"
              @select="select"
            />
          </template>
        </Form>
      </a-card>
      <!-- 只展示当前工作获权字段和受影响的兼职支援。 -->
      <a-card v-if="job.length" :title="t('current')">
        <dl class="grid gap-5 md:grid-cols-3">
          <div v-for="field in job" :key="field.key" class="flex gap-3">
            <dt class="w-24 text-right font-medium">{{ t(field.key) }}</dt>
            <dd>{{ field.value }}</dd>
          </div>
        </dl>
        <Assignments v-if="employee" :employee="employee" :day="data.lastDay" />
      </a-card>
      <Checklist
        v-model="data.handovers"
        :owners="owners ?? []"
        :saved="saved"
      />
    </div>
    <!-- 保存失败不清空。冲突或不明状态只有回读入口。 -->
    <section
      v-if="error"
      class="bg-card text-destructive rounded-md p-4"
      role="alert"
    >
      {{ error }}
      <template v-if="conflict">
        <p>{{ t('submitFailed') }}</p>
        <a-button type="link" @click="emit('latest', target)">{{
          t('latest')
        }}</a-button>
        <a-button
          v-if="router.hasRoute('PersonnelMove')"
          type="link"
          @click="router.push({ name: 'PersonnelMove' })"
          >{{ t('goMove') }}</a-button
        >
      </template>
    </section>
    <a-space v-if="!conflict">
      <a-button v-if="checking" :loading="busy" @click="run(false)">{{
        t('QUERY')
      }}</a-button>
      <template v-else>
        <a-button :disabled="busy" @click="prepare(false)">{{
          t('saveDraft')
        }}</a-button>
        <a-button type="primary" :loading="busy" @click="prepare(true)">{{
          t('SUBMIT')
        }}</a-button>
        <span v-if="dirty" class="text-orange-600">{{ t('unsaved') }}</span>
      </template>
    </a-space>
    <!-- 确认弹窗同时说明交接未完并不阻止送审。 -->
    <Confirm
      :title="t('submitAsk')"
      :confirm-text="t('confirmSubmit')"
      :confirm-loading="busy"
    >
      <p v-if="employee">
        {{ t('summary', { name: employeeLabel(employee), day: data.lastDay }) }}
      </p>
      <p v-if="unfinished" class="my-3">
        {{ t('unfinished', { count: unfinished }) }}
      </p>
      <p>{{ t('withdrawFirst') }}</p>
      <Assignments v-if="employee" :employee="employee" :day="data.lastDay" />
    </Confirm>
    <Discard :title="t('return')">{{ t('discard') }}</Discard>
  </Page>
</template>
