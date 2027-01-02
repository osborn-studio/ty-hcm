<script setup lang="ts">
// 详情右栏：现在卡在哪，以及入职信息。没有返回的项目不显示。
import type { Detail } from './issue';
import type { EntryRow } from './list';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { PersonnelTag } from '#/views/app/personnel/shared';

import OsCard from '../../../components/os/os-card.vue';
import OsFacts from '../../../components/os/os-facts.vue';
import OsStatus from '../../../components/os/os-status.vue';
import EntryMasked from './entry-masked.vue';
import { unitText } from './issue-schema';
import { blockedText, filler, label, situationText } from './presentation';

const props = defineProps<{
  detail: Partial<Detail>; // 本次读到的详情
  progress?: string; // 最新进度
  row: EntryRow; // 清单行，只有获权的字段
  situation?: string; // 仍然有效的当前情况
  waiting?: string; // 现在等谁，办完的为空
}>();

// 没有人要办的单子不写等谁。
const finished = computed(() => props.detail.stage === 'APPLIED');

// 清单行上获权的几项，没返回的不列。
const facts = computed(() => {
  const { effectiveOn, filledBy, owner, positionName, relationName } =
    props.row;
  const { name, status } = filler(filledBy);
  const filled =
    name && status
      ? $t('osEntry.detail.filled', { name, status: label(status.key) })
      : name;
  const place = [props.row.storeName, positionName].filter(Boolean).join(' · ');
  const fields: [string, string | undefined][] = [
    ['effectiveOn', effectiveOn],
    ['position', place],
    ['relationName', relationName],
    ['filledBy', filled],
    ['owner', owner],
  ];
  return fields.flatMap(([key, value]) =>
    value ? [{ key, label: label(key), value }] : [],
  );
});

// 只读取办理时获准展示的名称。
const named: [string, string][] = [
  ['company', 'company'],
  ['store', 'store'],
  ['position', 'post'],
  ['department', 'department'],
  ['worksite', 'worksite'],
  ['supervisor', 'supervisor'],
  ['relation', 'employment'],
  ['payGroup', 'payGroup'],
];

// 工资默认遮住，有权看并且有金额时接口才给这一项。单位照常显示。
const pay = computed(() => {
  const { arrangement = {}, masked } = props.detail;
  return masked?.salary === undefined ? undefined : unitText(arrangement);
});

// 编制只在接口返回时才有内容。
function seatText(terms: NonNullable<Detail['arrangement']>) {
  const seat = terms.seat ?? terms.balance;
  return seat ? label(seat === 'COUNT' ? 'yes' : 'no') : undefined;
}

// 只对获权且设有名称的项生成标题。
const terms = computed(() => {
  const names = props.detail.names ?? {};
  const plan = props.detail.arrangement;
  const fields: [string, string | undefined][] = named.map(([key, title]) => [
    title,
    names[key],
  ]);
  if (plan)
    fields.push(
      ['start', plan.date],
      ['probationEnd', plan.probationEnd],
      ['exemptReason', plan.exemptReason],
      ['seat', seatText(plan)],
    );
  const rows = fields.flatMap(([key, value]) =>
    value ? [{ key, label: label(key), value }] : [],
  );
  // 工资的内容由「查看」那一格自己显示。
  if (pay.value !== undefined)
    rows.push({ key: 'amount', label: label('amount'), value: '' });
  return rows;
});
</script>

<template>
  <OsCard :title="$t('osEntry.detail.stuck')">
    <div class="entry-aside-now">
      <OsStatus v-if="blockedText(progress)" kind="bad">
        {{ blockedText(progress) }}
      </OsStatus>
      <PersonnelTag v-else :value="progress" />
      <strong v-if="waiting">{{ waiting }}</strong>
    </div>
    <p v-if="finished" class="entry-aside-text">
      {{ $t('osEntry.detail.finished') }}
    </p>
    <p v-else-if="situation" class="entry-aside-text">
      {{ situationText(situation) }}
    </p>
  </OsCard>
  <OsCard
    v-if="facts.length > 0 || terms.length > 0"
    :title="$t('osEntry.detail.info')"
  >
    <OsFacts v-if="facts.length > 0" :rows="facts" />
    <!-- 安排按本单权限单独返回，没有返回时连标题也不留。 -->
    <template v-if="terms.length > 0">
      <h3 class="entry-aside-title">{{ label('terms') }}</h3>
      <OsFacts :rows="terms">
        <template #amount>
          <EntryMasked
            :case-id="row.caseId"
            item="salary"
            :label="label('amount')"
            :unit="pay"
          />
        </template>
      </OsFacts>
    </template>
  </OsCard>
</template>

<style scoped>
.entry-aside-now {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
}

.entry-aside-text {
  margin: var(--os-s2) 0 0;
  overflow-wrap: anywhere;
}

.entry-aside-title {
  margin: var(--os-s4) 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
}
</style>
