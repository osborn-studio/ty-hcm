<script setup lang="ts">
// 图46、47离职办理。以保存后的修订为准，预览和提交失败都保留当前输入。
import type { DailyQuery } from '../personnel/roster-daily';
import type { Editing } from './detail';
import type { Draft, Employee } from './issue';
import type { Row } from './list';

import { computed, ref, shallowRef } from 'vue';
import { useRouter } from 'vue-router';

import { useVbenModal } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  personnelFailure,
  personnelLabel,
  personnelMessage,
  usePersonnel,
} from '#/api';
import {
  OsCard,
  OsNotice,
  OsPage,
  OsStatus,
  OsSteps,
  useSeen,
} from '#/components/os';
import { PersonnelCompare, PersonnelTag } from '#/views/app/personnel/shared';
import ActionBar from '#/views/app/workflow/tickets/action-bar.vue';
import { say } from '#/views/app/workflow/tickets/text';
import WideFacts from '#/views/app/workflow/tickets/wide-facts.vue';

import Assignments from './assignments.vue';
import Checklist from './checklist.vue';
import {
  canSubmit,
  latestDraft,
  prepareEmployee,
  responsibleChoices,
} from './detail';
import { copyDraft, sameDraft } from './draft';
import { employeeLabel, latestEmployee, visibleJob } from './employee';
import EmployeePicker from './employee-picker.vue';
import {
  dateBounds,
  dateProblem,
  draftBody,
  issueProblem,
  reasons,
} from './issue';
import { t } from './presentation';
import { draftWorkflow, queryOnly } from './workflow';

const props = defineProps<{
  initial?: string; // 花名册行键
  original?: Draft; // 已存内容
  person?: Employee; // 同一工作
  reload: () => Promise<Row[]>; // 回读原单
  row?: Row; // 获权原单
}>();
const emit = defineEmits<{
  close: [];
  refresh: [];
  reopen: [value: Editing];
}>(); // 关闭与回读
const api = usePersonnel();
const router = useRouter();
let originalQuery: DailyQuery | undefined; // 本次选择的原名册条件
const reviewed = shallowRef<Employee>(); // 建稿冲突回读的最新工作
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
const failureNote = useSeen(error); // 失败说明，出现时滚到眼前
let submitting = false; // 回查原动作
// 标题写给谁办。没有姓名权限时只写办什么。
const heading = computed(() => {
  const name = employee.value?.fields?.name;
  return name ? say('exitEdit.for', { name }) : t('start');
});
const asking = ref(false); // 正在核对后提交
const steps = computed(() => {
  const now = asking.value ? 2 : Number(!!employee.value);
  return ['person', 'fill', 'check'].map((key, i) => {
    const waiting = i === now ? ('now' as const) : ('wait' as const);
    const state = i < now ? ('done' as const) : waiting;
    return { key, state, title: say(`exitEdit.${key}`) };
  });
});
const workflow = draftWorkflow(
  {
    read: api.approval.ReadPersonnelPageCompare,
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

// 选择员工后同时交代补办下限与锁期，禁选日也能了解依据。
const bounds = computed(() =>
  employee.value ? dateBounds(employee.value) : undefined,
);
// 分三列填写员工、末日和原因，说明独占一行。
const [Form, form] = useVbenForm({
  layout: 'vertical',
  commonConfig: { componentProps: { class: 'w-full' } },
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
      componentProps: {
        valueFormat: 'YYYY-MM-DD',
        // 只取日历所示业务日期，不按电脑时区平移。
        disabledDate: (day: { format: (pattern: string) => string }) =>
          !!employee.value &&
          !!dateProblem(employee.value, day.format('YYYY-MM-DD')),
      },
      // 说明另起一行，避免窄屏下最后工作日被压到只剩年份。
      wrapperClass: 'flex-col items-start gap-1',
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
  openAutoFocus: true, // 打开后焦点进到弹窗里
  onConfirm: () => run(true),
  onOpenChange: (open) => (asking.value = open),
  onBeforeClose: () => !busy.value,
});
const [Discard, discard] = useVbenModal({
  openAutoFocus: true,
  onConfirm: () => emit('close'),
});

// 保留交接事项，单独更新表单字段。
function sync(values: Record<string, unknown>) {
  for (const key of ['reason', 'explanation', 'lastDay'] as const) {
    data.value[key] = String(values[key] ?? '');
  }
}

// 换人不保留原员工的原因和事项。
async function select(value?: Employee, source?: DailyQuery) {
  originalQuery = source;
  if (employee.value) {
    data.value = copyDraft();
    await form.resetForm();
  }
  employee.value = value && prepareEmployee(value);
  await form.setFieldValue('employee', value?.employmentNo);
}

// 确认前读回最新输入。补办日期按公司锁期和最近变动核实。
async function prepare(submit: boolean) {
  if (busy.value || checking.value || conflict.value) return;
  if (submit && !canSubmit(props.row)) return;
  const checked = await form.validate();
  if (!checked.valid || !employee.value) return;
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
    emit('refresh');
    if (submitting) emit('close');
    else notification.success({ message: t('saved') });
  } catch (error_) {
    failed(error_);
  } finally {
    busy.value = false;
    confirm.close();
  }
}

// 版本失效时先看最新内容，超时只提供原号核对。
function failed(e: unknown) {
  const code = personnelFailure(e);
  checking.value = queryOnly(code, workflow.sent(), checking.value);
  conflict.value = code === 409;
  error.value = conflict.value ? t('conflict') : personnelMessage(e);
}

// 并发修改需先按原查询核对本页最新稿，原输入保持不变。
const fresh = shallowRef<Editing>();
const comparison = computed(() => {
  if (!fresh.value) return [];
  const before = fresh.value.original;
  const after = data.value;
  return [
    { label: t('effectiveOn'), before: before.lastDay, after: after.lastDay },
    {
      label: t('exitReason'),
      before: personnelLabel('exitReason', before.reason),
      after: personnelLabel('exitReason', after.reason),
    },
    {
      label: t('explanation'),
      before: before.explanation,
      after: after.explanation,
    },
    { label: t('tasks'), before: taskText(before), after: taskText(after) },
  ];
});

// 只对照可核对的交接名和填写情况。
function taskText(source: Draft) {
  return source.handovers
    .map((item) =>
      [item.title, t(item.completed ? 'done' : 'open'), item.note].join(' · '),
    )
    .join('\n');
}

// 原单不在当前页时禁止替换定位。
async function latest() {
  if (!target.value) return reviewJob();
  try {
    fresh.value = await latestDraft(
      target.value,
      props.reload,
      api.approval.ReadPersonnelPageCompare,
    );
  } catch (error_) {
    error.value = personnelMessage(error_);
  }
}

// 首次保存还没有原单。保留填写内容，展示最新工作，失效则要求回名册重选。
async function reviewJob() {
  if (!employee.value || !originalQuery || busy.value) return;
  busy.value = true;
  reviewed.value = undefined;
  try {
    const row = await latestEmployee(
      employee.value,
      originalQuery,
      api.roster.DetailDaily,
    );
    reviewed.value = prepareEmployee(row);
  } catch (error_) {
    error.value =
      personnelFailure(error_) === 409
        ? t('chooseAgain')
        : personnelMessage(error_);
  } finally {
    busy.value = false;
  }
}

const reviewedFacts = computed(() =>
  visibleJob(reviewed.value ?? {}).map(({ key, value }) => ({
    key,
    label: t(key),
    value,
  })),
);

// 采用最新工作后仍须重新确认日期和交接，不能自动提交。
function acceptJob() {
  if (!reviewed.value) return;
  employee.value = reviewed.value;
  reviewed.value = undefined;
  conflict.value = false;
  error.value = '';
}

// 返回时提醒尚未保存的输入。
async function leave() {
  // 正在提交或结果没查清时先留在原处。
  if (busy.value || checking.value) return;
  sync(await form.getValues());
  if (dirty.value) discard.open();
  else emit('close');
}
</script>
<template>
  <OsPage :back="t('return')" :title="heading" @back="leave">
    <template #description><PersonnelTag value="DRAFT" /></template>
    <template #top>
      <OsSteps
        class="exit-steps"
        :label="say('exitEdit.steps')"
        :steps="steps"
      />
    </template>
    <div :inert="checking || busy || conflict" class="exit-form">
      <OsCard :title="t('info')">
        <!-- 选完人才知道日期能填到多早，读屏也要读到。 -->
        <div
          v-if="bounds?.permanent || bounds?.first"
          class="mb-3"
          role="status"
        >
          <OsNotice v-if="bounds.permanent">{{ t('permanentLock') }}</OsNotice>
          <OsNotice v-else>
            <strong>{{ t('earliestDay', { day: bounds.first ?? '' }) }}</strong>
            <span v-if="bounds.change" class="ml-3">{{
              t('changeDate', { day: bounds.change })
            }}</span>
            <span v-if="bounds.lock" class="ml-3">{{
              t('lockThrough', { day: bounds.lock })
            }}</span>
          </OsNotice>
        </div>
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
      </OsCard>
      <!-- 只展示当前工作获权字段和受影响的兼职支援。 -->
      <OsCard v-if="job.length > 0" :title="t('current')">
        <dl class="exit-job">
          <div v-for="field in job" :key="field.key">
            <dt>{{ t(field.key) }}</dt>
            <dd>{{ field.value }}</dd>
          </div>
        </dl>
        <OsNotice v-if="employee?.exitOptions?.permanentlyLocked" kind="bad">
          {{ t('permanentLock') }}
        </OsNotice>
        <Assignments v-if="employee" :employee="employee" :day="data.lastDay" />
      </OsCard>
      <Checklist
        v-model="data.handovers"
        :owners="responsibleChoices(employee)"
        :saved="saved"
      />
    </div>
    <!-- 保存失败不清空。冲突或不明状态只有回读入口。 -->
    <OsNotice v-if="error" ref="failureNote" kind="bad">
      {{ error }}
      <p v-if="conflict">{{ t('submitFailed') }}</p>
      <template v-if="conflict" #action>
        <a-button @click="latest">{{ t('latest') }}</a-button>
        <a-button
          v-if="router.hasRoute('PersonnelMove')"
          type="link"
          @click="router.push({ name: 'PersonnelMove' })"
        >
          {{ t('goMove') }}
        </a-button>
      </template>
    </OsNotice>
    <!-- 冲突时先看最新工作或最新稿，由经办人决定接着填哪一份。 -->
    <OsCard v-if="reviewed" :title="employeeLabel(reviewed)">
      <WideFacts :rows="reviewedFacts" />
      <Assignments :employee="reviewed" :day="data.lastDay" />
      <a-button class="mt-3" @click="acceptJob">{{ t('useJob') }}</a-button>
    </OsCard>
    <OsCard v-if="fresh" :title="t('latest')">
      <PersonnelCompare conflict :rows="comparison" />
      <a-button class="mt-3" @click="emit('reopen', fresh)">
        {{ t('useLatest') }}
      </a-button>
    </OsCard>
    <ActionBar v-if="!conflict">
      <template v-if="dirty && !checking" #hint>
        <OsStatus kind="note">{{ t('unsaved') }}</OsStatus>
      </template>
      <a-button v-if="checking" :loading="busy" @click="run(false)">
        {{ t('QUERY') }}
      </a-button>
      <template v-else>
        <a-button :disabled="busy" @click="prepare(false)">
          {{ t('saveDraft') }}
        </a-button>
        <a-button
          v-if="canSubmit(row)"
          type="primary"
          :loading="busy"
          @click="prepare(true)"
        >
          {{ t('SUBMIT') }}
        </a-button>
      </template>
    </ActionBar>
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
    <Discard
      :cancel-text="say('leave.stay')"
      :confirm-text="say('leave.go')"
      :title="t('discard')"
    >
      {{ say('leave.dirty') }}
    </Discard>
  </OsPage>
</template>
<style scoped>
.exit-steps {
  margin-bottom: var(--os-s5);
}

.exit-form {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}

/* 现在的情况：电脑三列，手机一列，项目名在上、内容在下。 */
.exit-job {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: var(--os-s3) var(--os-s5);
  margin: 0;
}

.exit-job dt {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.exit-job dd {
  margin: 0;
  overflow-wrap: anywhere;
}
</style>
