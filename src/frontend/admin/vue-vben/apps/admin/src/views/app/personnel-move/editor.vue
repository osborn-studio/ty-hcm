<script setup lang="ts">
// 图42至44编辑页。保存与提交分开，二次确认前重读原单。
import type { Save } from './commands';
import type { Draft, Employee as Worker } from './intent';
import type { Kind, Row } from './list';

import {
  computed,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  watch,
} from 'vue';

import { Page } from '@vben/common-ui';

import {
  Alert as AAlert,
  DatePicker as ADatePicker,
  notification,
} from 'ant-design-vue';

import { personnelFailure, personnelMessage, usePersonnel } from '#/api';

import { dailySession } from '../personnel/roster-daily';
import {
  PersonnelCompare,
  PersonnelState,
  PersonnelTag,
} from '../personnel/shared';
import Action from './action.vue';
import Checks from './checks.vue';
import { save, saveResult } from './commands';
import Employee from './employee.vue';
import Fields from './fields.vue';
import { build, conflict, validate } from './intent';
import { actionsFor } from './list';
import { t } from './presentation';
import { freshRow, readRevision, resume, submitRow } from './revision';
import { operation } from './session';

const props = defineProps<{
  initial?: string;
  regularize?: boolean;
  row?: Row;
}>(); // 原单或名册定位
const emit = defineEmits<{ close: []; done: []; refresh: [] }>();
const person = shallowRef<Worker>();
const kind = ref<Kind>();
const day = ref<string>();
const today = ref(''); // 公司当日
const draft = ref<Draft>(); // 未保存的输入
const row = shallowRef<Row | undefined>(props.row); // 当前修订
const review = shallowRef<Row>(); // 提交确认
const latest = shallowRef<Awaited<ReturnType<typeof readRevision>>>(); // 409最新内容
const found = shallowRef<Row[]>(); // 未知结果仅回读
const session = dailySession();
const api = usePersonnel(clear);
const busy = ref(false);
const ready = ref(!props.row);
const error = ref('');
const dirty = ref(false);
const task = operation(
  (data: { requestId: string } & Save) => save(data, api.move),
  lookup,
  (data) => saveResult(data, api.approval.ReadPersonnelPageCompare),
);
const locked = computed(() => task.unknown.value || task.conflict.value);
const invalid = computed(() => draft.value && validate(draft.value));
const canSubmit = computed(
  () => !row.value || actionsFor(row.value).includes('SUBMIT'),
);
const name = computed(() =>
  [person.value?.fields?.name, person.value?.fields?.staffNo]
    .filter(Boolean)
    .join(' · '),
);

// 换人、关闭和失权解除前一份原稿。
function clear() {
  session.clear();
  person.value = undefined;
  draft.value = undefined;
  latest.value = undefined;
  found.value = undefined;
  review.value = undefined;
  row.value = undefined;
}

// 更换员工时不沿用原类型和日期。
function select(employee?: Worker, companyDay = '') {
  person.value = employee;
  today.value = companyDay;
  kind.value = undefined;
  draft.value = undefined;
  error.value = '';
}

// 切换类型撤下全部无关字段。
watch(kind, (value) => {
  const employee = person.value;
  if (!employee || !value || row.value) return;
  draft.value = {
    employee,
    kind: value,
    day: day.value ?? '',
    today: today.value,
    reason: '',
    company: employee.fields?.company,
    store: employee.fields?.store,
  };
});
watch(day, (value) => {
  if (draft.value) draft.value.day = value ?? '';
});
watch(
  draft,
  () => {
    dirty.value = true;
    error.value = '';
  },
  { deep: true, flush: 'sync' },
);

// 读取办理页投影，原工资始终独立授权。
function read(source: Row) {
  return readRevision(
    source,
    api.approval.ReadPersonnelPageCompare,
    api.move.ReadPersonnelMovePay,
  );
}

// 退回、撤回或已保存的单据必须绑定原工作。
async function load() {
  if (!props.row) return;
  const valid = session.start();
  error.value = '';
  try {
    const data = await read(props.row);
    if (!valid()) return;
    const original = resume(data.reply, data.pay);
    person.value = original.employee;
    kind.value = original.kind;
    day.value = original.day;
    draft.value = original;
    dirty.value = false;
    ready.value = true;
  } catch (error_) {
    if (valid()) error.value = personnelMessage(error_);
  }
}

// 版本冲突时查最新内容，不能凭姓名或列表匹配推断受理。
async function lookup() {
  if (!row.value?.caseId) {
    const keyword = person.value?.fields?.staffNo ?? person.value?.fields?.name;
    const result = await api.move.ListPersonnelMoves({
      keyword,
      page: 1,
      pageSize: 20,
    });
    found.value = result.items ?? [];
    return;
  }
  const current = await freshRow(row.value.caseId, api.move.ListPersonnelMoves);
  found.value = [current];
  latest.value = await read(current);
}

// 保存成功用原单最新版本，后续只保存新修改。
async function persist(value: Draft) {
  if (!dirty.value && row.value) return;
  const receipt = task.unknown.value
    ? await task.query()
    : await task.run({ intent: build(value), row: row.value });
  if (!receipt) return;
  row.value = submitRow(receipt, row.value);
  dirty.value = false;
  notification.success({ message: t('saved') });
  emit('refresh');
}

// 重新读回允许动作；不从保存成功推断拥有送审权。
async function reloadSaved(submit: boolean) {
  if (!row.value?.caseId) return;
  const current = await freshRow(row.value.caseId, api.move.ListPersonnelMoves);
  if (
    row.value.version !== current.version ||
    row.value.revisionId !== current.revisionId
  ) {
    task.conflict.value = true;
    return;
  }
  row.value = current;
  if (!submit) return;
  if (actionsFor(current).includes('SUBMIT')) review.value = current;
  else error.value = t('notFound');
}

// 只要保存失败，当前输入继续留在原表单。
async function act(submit = false) {
  if (busy.value || !draft.value) return;
  if (!locked.value && invalid.value) {
    error.value = t(invalid.value);
    return;
  }
  const valid = session.start();
  busy.value = true;
  try {
    if (task.conflict.value) return await lookup();
    await persist(draft.value);
    if (valid()) await reloadSaved(submit);
  } catch (error_) {
    if (valid()) failed(error_);
  } finally {
    busy.value = false;
  }
}

// 已保存但回读失败时也不能直接重建申请。
function failed(e: unknown) {
  if (!task.unknown.value && personnelFailure(e) === 409)
    task.conflict.value = true;
  error.value = personnelMessage(e);
}

// 版本冲突保留可见的双方差异，不重新提交。
function field(key: string, before?: string, after?: string) {
  return { label: t(key), before, after };
}
const differences = computed(() => {
  const current = latest.value?.reply;
  const mine = draft.value;
  if (!current || !mine) return [];
  const detail = current.comparison;
  return [
    field('effectiveOn', current.date, mine.day),
    field('reason', detail?.reason, mine.reason),
    field('position', detail?.after?.position, mine.post?.positionName),
    field('payGroup', detail?.after?.payGroup, mine.group?.name),
  ];
});
onMounted(load);
onBeforeUnmount(clear);
</script>

<template>
  <Page auto-content-height content-class="flex flex-col gap-3 overflow-auto">
    <header class="bg-card flex items-center gap-3 rounded-md p-3">
      <a-popconfirm
        v-if="dirty && !locked"
        :title="t('discard')"
        @confirm="emit('close')"
      >
        <a-button type="link" :disabled="busy">‹ {{ t('back') }}</a-button>
      </a-popconfirm>
      <a-button v-else type="link" :disabled="busy" @click="emit('close')">
        ‹ {{ t('back') }}
      </a-button>
      <a-divider type="vertical" />
      <strong>{{ t('start') }}</strong>
      <PersonnelTag value="DRAFT" />
    </header>
    <PersonnelState
      :state="ready ? 'ready' : error ? 'failed' : 'loading'"
      :message="error"
      @retry="load"
    >
      <div class="flex flex-col gap-3" :inert="busy || locked || !!review">
        <Employee
          v-if="!row"
          v-model:kind="kind"
          v-model:date="day"
          :initial="initial"
          :regularize="regularize"
          @select="select"
        />
        <!-- 已保存的原单不能换工作或类型。 -->
        <a-card v-else size="small" :title="t('select')">
          <a-space>
            <strong>{{ name }}</strong>
            <PersonnelTag group="move" :value="kind" /> {{ t('effectiveOn') }}
            <ADatePicker v-model:value="day" value-format="YYYY-MM-DD" />
          </a-space>
        </a-card>
        <Fields v-if="draft" :key="kind" v-model="draft" />
      </div>
      <AAlert
        v-if="error || locked"
        type="warning"
        show-icon
        :message="
          locked ? t(task.unknown.value ? 'pendingResult' : 'mismatch') : error
        "
      />
      <div v-if="found" class="bg-card rounded-md p-4">
        <strong>{{ t('latest') }}</strong>
        <p v-for="item in found" :key="item.caseId">
          {{
            [item.employeeName, item.content, item.effectiveOn, item.situation]
              .filter(Boolean)
              .join(' · ')
          }}
        </p>
        <Checks
          v-if="latest?.reply.comparison"
          :detail="latest.reply.comparison"
          :pay="latest.pay"
        />
        <PersonnelCompare conflict :rows="differences" />
      </div>
      <a-space v-if="draft">
        <a-button v-if="locked" type="primary" :loading="busy" @click="act()">
          {{ t(task.unknown.value ? 'QUERY' : 'look') }}
        </a-button>
        <template v-else>
          <a-button :loading="busy" @click="act()">{{ t('save') }}</a-button>
          <a-button
            v-if="canSubmit"
            type="primary"
            :disabled="!!conflict(draft)"
            :loading="busy"
            @click="act(true)"
          >
            {{ t('SUBMIT') }}
          </a-button>
          <span v-if="dirty" class="text-orange-600">{{ t('unsaved') }}</span>
        </template>
      </a-space>
    </PersonnelState>
    <Action
      v-if="review"
      :row="review"
      action="SUBMIT"
      @close="review = undefined"
      @done="emit('done')"
      @refresh="emit('refresh')"
    />
  </Page>
</template>
