<script setup lang="ts">
// 图42至43按选择显示单一表单，左边为授权原值，右边为拟变更。
import type { Draft } from './intent';
import type { Kind } from './list';

import { computed } from 'vue';

import {
  Alert as AAlert,
  DatePicker as ADatePicker,
  Form as AForm,
  FormItem as AFormItem,
} from 'ant-design-vue';

import { personnelLabel } from '#/api';

import { groupUnit } from '../personnel-entry/issue';
import { original, postName } from './directory';
import { conflict, currentPost } from './intent';
import { t } from './presentation';
import { payRule } from './rules';
import Seats from './seats.vue';
import Targets from './targets.vue';

const d = defineModel<Draft>({ required: true }); // 按员工、类型重新建立
const pay = computed(() =>
  payRule(d.value.kind, d.value.employee, d.value.group),
);
const before = computed(() => original(d.value.employee, d.value.kind));
const block = computed(() => conflict(d.value));
const end = computed(() => currentPost(d.value));
const seatKinds = ['GRADE', 'TRANSFER', 'PART_TIME', 'RELATION'];
const hints: Partial<Record<Kind, string>> = {
  TRANSFER: 'receiveHint',
  PART_TIME: 'partHint',
  END_PART: 'endPartHint',
  SECONDMENT: 'supportHint',
  END_SUPPORT: 'endSupportHint',
  RELATION: 'typeHint',
};
const notes: Partial<Record<Kind, string>> = {
  PROBATION: 'regularNote',
  GRADE: 'promotionNote',
  SECONDMENT: 'supportNote',
  PART_TIME: 'partNote',
};
// 对照日期只对业务日期做日历加减，避免使用浏览器所在地。
const prior = computed(() => {
  if (!d.value.day) return '';
  const date = new Date(`${d.value.day}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() - 1);
  return date.toISOString().slice(0, 10);
});

// 提前结束只显示有效原记录及其含末日的期间。
const endings = computed(() => {
  const { today, kind, employee } = d.value;
  return (employee.posts ?? [])
    .filter(
      (p) =>
        p.kind === (kind === 'END_PART' ? 'PART_TIME' : 'SECONDMENT') &&
        p.segmentNo &&
        (!p.from || p.from <= today) &&
        (!p.lastDay || p.lastDay >= today),
    )
    .map((p) => ({
      value: p.segmentNo,
      label: [postName(p), p.from, p.lastDay].filter(Boolean).join(' · '),
    }));
});

// 计薪口径与金额分开，保留十进制原文。
function unit(after = false) {
  const { employee, group } = d.value;
  const current =
    after && group
      ? group
      : { unit: employee.salaryUnit, currency: employee.currency };
  const name = groupUnit(current);
  return [current.currency, name ? t(name) : ''].filter(Boolean).join('/');
}
</script>

<template>
  <AForm :label-col="{ style: { width: '140px' } }" class="flex flex-col gap-3">
    <AAlert
      v-if="block"
      type="error"
      show-icon
      :message="
        t('supportConflict', {
          first: block.from ?? '',
          last: block.lastDay ?? '',
          store: block.names?.store ?? '',
        })
      "
    />
    <div class="grid items-stretch gap-3 lg:grid-cols-2">
      <a-card
        v-if="
          Object.keys(before).length > 0 ||
          pay.visible ||
          d.kind === 'PROBATION' ||
          end?.lastDay
        "
        size="small"
      >
        <template #title>
          {{ t('before') }}
          <span
            v-if="prior && d.kind === 'TRANSFER'"
            class="text-muted-foreground ml-2 font-normal"
          >
            {{ t('until', { day: prior }) }}
          </span>
        </template>
        <AFormItem
          v-for="(value, key) in before"
          :key="key"
          :label="t(String(key))"
        >
          {{ value }}
        </AFormItem>
        <AFormItem
          v-if="
            !before.status &&
            d.employee.fields?.status &&
            ['PROBATION', 'RELATION'].includes(d.kind)
          "
          :label="t('status')"
        >
          {{ personnelLabel('status', d.employee.fields.status) }}
        </AFormItem>
        <AFormItem v-if="pay.visible" :label="t('salary')">
          {{ pay.before }} {{ unit() }}
        </AFormItem>
        <AFormItem
          v-if="end?.lastDay && d.kind.startsWith('END_')"
          :label="t('originalLast')"
        >
          {{ end.lastDay }}
        </AFormItem>
      </a-card>
      <!-- 变动后不回显不属于当前类型的栏目。 -->
      <a-card size="small">
        <template #title>
          {{ t('after') }}
          <span
            v-if="d.day && !d.kind.startsWith('END_')"
            class="text-muted-foreground ml-2 font-normal"
          >
            {{ t('from', { day: d.day }) }}
          </span>
        </template>
        <AFormItem v-if="d.kind === 'PROBATION'" :label="t('status')">
          <a-tag color="green">{{ t('regular') }}</a-tag>
        </AFormItem>
        <Targets
          v-if="seatKinds.includes(d.kind) || d.kind === 'SECONDMENT'"
          v-model="d"
        />
        <AFormItem
          v-if="d.kind.startsWith('END_')"
          required
          :label="t(d.kind === 'END_PART' ? 'endPart' : 'endSupport')"
        >
          <a-select v-model:value="d.segmentNo" :options="endings" />
        </AFormItem>
        <AFormItem
          v-if="['PART_TIME', 'SECONDMENT'].includes(d.kind)"
          :required="d.kind === 'SECONDMENT'"
          :label="t(d.kind === 'SECONDMENT' ? 'supportEnd' : 'partEnd')"
        >
          <ADatePicker
            v-model:value="d.lastDay"
            value-format="YYYY-MM-DD"
            class="w-full"
          />
        </AFormItem>
        <AFormItem v-if="pay.visible" required :label="t('newSalary')">
          <a-input
            v-model:value="d.amount"
            inputmode="decimal"
            :suffix="unit(true)"
          />
        </AFormItem>
      </a-card>
    </div>
    <!-- 公用原因区，支援与提前结束不另占编制。 -->
    <a-card
      size="small"
      :title="t(seatKinds.includes(d.kind) ? 'seatReason' : 'reason')"
    >
      <div class="grid gap-4 lg:grid-cols-2">
        <Seats v-if="seatKinds.includes(d.kind)" v-model="d" />
        <AFormItem required :label="t(notes[d.kind] ?? 'changeNote')">
          <a-textarea v-model:value="d.reason" :rows="3" :maxlength="500" />
        </AFormItem>
      </div>
    </a-card>
    <AAlert
      v-if="hints[d.kind]"
      type="info"
      show-icon
      :message="t(hints[d.kind] ?? '')"
    />
  </AForm>
</template>
