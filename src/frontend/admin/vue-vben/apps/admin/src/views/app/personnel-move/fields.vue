<script setup lang="ts">
// 图42至43按选择显示单一表单，左边为授权原值，右边为拟变更。
import type { salaryReader } from '../personnel/detail/reveal';
import type { Draft } from './intent';
import type { Kind } from './list';

import { computed, useId } from 'vue';

import {
  DatePicker as ADatePicker,
  Form as AForm,
  FormItem as AFormItem,
} from 'ant-design-vue';

import { personnelLabel } from '#/api';
import { OsCard, OsFacts, OsNotice } from '#/components/os';

import { payUnit } from '../personnel/detail/pay-unit';
import { PersonnelMasked } from '../personnel/shared';
import { maskedText } from '../personnel/shared/masked-value';
import { original, postName } from './directory';
import { conflict, currentPost } from './intent';
import { t } from './presentation';
import { activePosts, payRule } from './rules';
import Seats from './seats.vue';
import Targets from './targets.vue';

defineProps<{
  reveal?: ReturnType<typeof salaryReader>; // 变动前工资的「查看」，没有名册定位时不提供
}>();
const uid = useId(); // 把标签和控件连起来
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
  return activePosts(employee.posts, today)
    .filter(
      (p) => p.kind === (kind === 'END_PART' ? 'PART_TIME' : 'SECONDMENT'),
    )
    .map((p) => ({
      value: p.segmentNo,
      label: [postName(p), p.from, p.lastDay].filter(Boolean).join(' · '),
    }));
});

// 现在的情况：单位和岗位、员工状态、工资、原定结束日期，只列读到的。
const facts = computed(() => {
  const { employee, kind } = d.value;
  const values: Record<string, string | undefined> = { ...before.value };
  const status = employee.fields?.status;
  if (!values.status && status && ['PROBATION', 'RELATION'].includes(kind))
    values.status = personnelLabel('status', status);
  // 草稿再编辑另行读到的金额直接显示，新建时只有遮住的一项。
  if (pay.value.visible)
    values.salary = [pay.value.before ?? maskedText(), unit()].join(' ');
  if (kind.startsWith('END_')) values.originalLast = end.value?.lastDay;
  return Object.entries(values)
    .filter(([, value]) => value)
    .map(([key, value]) => ({ key, label: t(key), value }));
});

// 计薪口径与金额分开，保留十进制原文。
function unit(after = false) {
  const { employee, group } = d.value;
  const current =
    after && group
      ? group
      : { unit: employee.salaryUnit, currency: employee.currency };
  return payUnit(current.currency, current.unit);
}
</script>

<template>
  <AForm class="move-fields" layout="vertical">
    <OsNotice v-if="block" kind="bad">
      {{
        t('supportConflict', {
          first: block.from ?? '',
          last: block.lastDay ?? '',
          store: block.names?.store ?? '',
        })
      }}
    </OsNotice>
    <div class="move-sides">
      <!-- 左边是现在的情况，只看不改。 -->
      <OsCard v-if="facts.length > 0" :title="t('before')">
        <template v-if="prior && d.kind === 'TRANSFER'" #extra>
          <span class="move-since">{{ t('until', { day: prior }) }}</span>
        </template>
        <OsFacts :rows="facts">
          <template v-if="pay.visible && !pay.before" #salary>
            <PersonnelMasked
              :guard="reveal?.guard"
              :label="t('salary')"
              :read="reveal?.read"
              :subject="d.employee.key"
            >
              <span>{{ unit() }}</span>
            </PersonnelMasked>
          </template>
        </OsFacts>
      </OsCard>
      <!-- 变动后不回显不属于当前类型的栏目。 -->
      <OsCard :title="t('after')">
        <template v-if="d.day && !d.kind.startsWith('END_')" #extra>
          <span class="move-since">{{ t('from', { day: d.day }) }}</span>
        </template>
        <OsFacts
          v-if="d.kind === 'PROBATION'"
          :rows="[{ key: 'status', label: t('status'), value: t('regular') }]"
        />
        <Targets
          v-if="seatKinds.includes(d.kind) || d.kind === 'SECONDMENT'"
          v-model="d"
        />
        <AFormItem
          v-if="d.kind.startsWith('END_')"
          :html-for="`${uid}-end`"
          required
          :label="t(d.kind === 'END_PART' ? 'endPart' : 'endSupport')"
        >
          <a-select
            :id="`${uid}-end`"
            v-model:value="d.segmentNo"
            :options="endings"
          />
        </AFormItem>
        <AFormItem
          v-if="['PART_TIME', 'SECONDMENT'].includes(d.kind)"
          :html-for="`${uid}-last`"
          :required="d.kind === 'SECONDMENT'"
          :label="t(d.kind === 'SECONDMENT' ? 'supportEnd' : 'partEnd')"
        >
          <ADatePicker
            :id="`${uid}-last`"
            v-model:value="d.lastDay"
            value-format="YYYY-MM-DD"
            class="w-full"
          />
        </AFormItem>
        <AFormItem
          v-if="pay.visible"
          :html-for="`${uid}-pay`"
          required
          :label="t('newSalary')"
        >
          <a-input
            :id="`${uid}-pay`"
            v-model:value="d.amount"
            inputmode="decimal"
            :suffix="unit(true)"
          />
        </AFormItem>
      </OsCard>
    </div>
    <!-- 公用原因区，支援与提前结束不另占编制。 -->
    <OsCard :title="t(seatKinds.includes(d.kind) ? 'seatReason' : 'reason')">
      <div class="move-sides">
        <Seats v-if="seatKinds.includes(d.kind)" v-model="d" />
        <AFormItem
          :html-for="`${uid}-why`"
          required
          :label="t(notes[d.kind] ?? 'changeNote')"
        >
          <a-textarea
            :id="`${uid}-why`"
            v-model:value="d.reason"
            :maxlength="500"
            :rows="3"
          />
        </AFormItem>
      </div>
    </OsCard>
    <OsNotice v-if="hints[d.kind]">{{ t(hints[d.kind] ?? '') }}</OsNotice>
  </AForm>
</template>
<style scoped>
.move-fields {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}

/* 电脑上左右对照，窄了上下排。 */
.move-sides {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--os-s4);
  align-items: start;

  @media (width <= 1024px) {
    grid-template-columns: minmax(0, 1fr);
  }
}

.move-since {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
