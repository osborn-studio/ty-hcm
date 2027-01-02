<script setup lang="ts">
// 负责人增减记录。姓名、门店和原因都取自后端，按返回顺序列出。
import type { StewardCandidate, StewardRecord } from './steward-session';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsTimeline } from '#/components/os';

const props = defineProps<{ rows: readonly StewardRecord[] }>();

/** 姓名带门店，多人用顿号连接。 */
function names(rows?: StewardCandidate[]) {
  return (rows ?? [])
    .map((row) => [row.name, row.store].filter(Boolean).join(' · '))
    .filter(Boolean)
    .join('、');
}

// 保留原始时区时刻，不用浏览器换算公司时间。
function timeText(value?: string) {
  return value ? value.replace('T', ' ').slice(0, 16) : $t('os.none');
}
const lines = computed(() =>
  props.rows.map((row, key) => ({
    key,
    text: row.actorName || $t('os.none'),
    time: timeText(row.changedAt),
  })),
);

// 没有增加或去掉谁时不列那一行，原因始终写。
function details(key: number | string) {
  const row = props.rows[Number(key)];
  return [
    { label: 'personnelFields.stewards.added', text: names(row?.added) },
    { label: 'personnelFields.stewards.removed', text: names(row?.removed) },
    {
      label: 'personnelFields.historyReason',
      text: row?.reason || $t('os.none'),
    },
  ].filter((item) => item.text);
}
</script>
<template>
  <OsTimeline
    data-testid="steward-history"
    :label="$t('personnelFields.stewards.history')"
    :rows="lines"
  >
    <template #default="{ row }">
      <div>{{ row.text }}</div>
      <p v-for="item in details(row.key)" :key="item.label">
        {{ $t(item.label) }} · {{ item.text }}
      </p>
    </template>
  </OsTimeline>
</template>
