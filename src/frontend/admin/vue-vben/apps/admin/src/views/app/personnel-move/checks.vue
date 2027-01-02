<script setup lang="ts">
// 经办与终审共用逐岗日期、原止日、缺额和锁定说明。
import type { Comparison } from '../personnel/approval/comparison';
import type { Pay } from './review';

import { computed } from 'vue';

import { personnelLabel } from '#/api';
import { OsChange, OsNotice } from '#/components/os';
import { say } from '#/views/app/workflow/tickets/text';

import { postFields } from '../personnel/approval/comparison';
import { deskTime } from '../personnel/approval/desk';
import Fields from '../personnel/approval/fields.vue';
import { PersonnelHistory } from '../personnel/shared';
import { choices } from './list';
import { t } from './presentation';
import { comparisonRows, conflictMessages } from './review';
import { problems } from './rules';

const props = defineProps<{
  day?: string; // 从哪天开始变
  detail: Comparison; // 当前版本核查
  pay?: Pay; // 单独获准的前后工资
  zone?: string; // 公司时区
}>();
const conflicts = computed(() =>
  conflictMessages(props.detail, t('conflictMissing')),
);
const result = computed(() => problems(props.detail));
const rows = computed(() =>
  comparisonRows(props.detail, props.pay, t).map((row) => {
    if (row.label !== t('status')) return row;
    return {
      ...row,
      before: row.before && personnelLabel('status', row.before),
      after: row.after && personnelLabel('status', row.after),
    };
  }),
);
// 前后相同的不算变化，合到最后一行写明不变。
const same = computed(() =>
  rows.value.filter((row) => row.before && row.before === row.after),
);
const changed = computed(() =>
  rows.value.filter((row) => !same.value.includes(row)),
);
const keep = computed(() => {
  const items = same.value.map((row) => `${row.label} ${row.before}`);
  const kept = say('change.keep');
  if (items.length === 0) return kept;
  return [
    say('change.same', { items: items.join(say('change.and')) }),
    kept,
  ].join(' ');
});
// 提前结束写到哪天为止，其余写从哪天开始。类型没返回时只写日期。
const since = computed(() => {
  const { day, detail } = props;
  if (!day) return '';
  if (!detail.moveType) return `${t('effectiveOn')} ${day}`;
  const ends = [choices.END_PART[1], choices.END_SUPPORT[1]];
  return t(ends.includes(detail.moveType) ? 'until' : 'from', { day });
});
const records = computed(
  () =>
    props.detail.records?.map((r) => ({
      ...r,
      at: deskTime(r.at, props.zone),
    })) ?? [],
);
</script>
<template>
  <!-- 晋升换岗与普通调动共用变动轴，按原单名称展示。 -->
  <p v-if="detail.moveType">
    {{ t('moveType') }} {{ personnelLabel('move', detail.moveType) }}
  </p>
  <!-- 先写从哪天开始变，再列现在和之后，最后一行写什么不变。 -->
  <p v-if="since" class="font-semibold">{{ since }}</p>
  <OsChange v-if="rows.length > 0" :keep="keep" :rows="changed" />
  <p v-if="detail.reason" class="whitespace-pre-wrap break-words">
    {{ t('reasonTitle') }} {{ detail.reason }}
  </p>
  <p v-if="detail.cancelReason" class="whitespace-pre-wrap break-words">
    {{ t('cancelReason') }} {{ detail.cancelReason }}
  </p>
  <Fields
    v-for="(post, i) in detail.posts"
    :key="i"
    title="headcount"
    :values="postFields(post)"
  />
  <!-- 缺额逐行说明首末日，不合成笼统的不可提交。 -->
  <OsNotice v-for="(p, i) in result.shortages" :key="i" kind="bad">
    {{
      t('short', {
        store: p.store ?? '',
        position: p.position ?? '',
        first: p.first ?? '',
        last: p.last ?? t('ongoing'),
        count: p.shortage ?? 0,
      })
    }}
  </OsNotice>
  <!-- 仅展示可见的在办单，空列表不推断送审结果。 -->
  <strong v-if="detail.conflicts?.length">{{ t('conflicts') }}</strong>
  <OsNotice v-for="(item, i) in conflicts" :key="i" kind="bad">
    {{ item }}
  </OsNotice>
  <p v-if="detail.numberCheck">
    {{ t('numberCheck') }} {{ detail.numberCheck }}
  </p>
  <p v-if="detail.lockCheck">{{ t('lockCheck') }} {{ detail.lockCheck }}</p>
  <!-- 锁期已经包含末日，按获准原文逐段列出。 -->
  <strong v-if="detail.lockPeriods?.length">{{ t('lockPeriods') }}</strong>
  <p v-for="(period, i) in detail.lockPeriods" :key="i">{{ period }}</p>
  <OsNotice v-if="detail.lockCheck === '锁定期冲突'" kind="bad">
    {{ t('locked') }}
  </OsNotice>
  <PersonnelHistory :rows="records" />
</template>
