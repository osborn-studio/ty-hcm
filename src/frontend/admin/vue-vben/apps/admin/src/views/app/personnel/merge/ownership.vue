<script setup lang="ts">
// 图 39 两个归属列，单条记录只能退回原档。
import type { Original, Pair } from './pair';

import { $t } from '@vben/locales';

import { Radio as ARadio } from 'ant-design-vue';

import { text as t } from './display';
import { workPeriod } from './review';

defineProps<{ rows: Original[]; pair: Pair }>();
const chosen = defineModel<Record<string, string>>({ required: true }); // 逐项人工勾选

// 只显示原工号，不以不透明定位作为标题。
function numbers(rows: Original[], side: string) {
  return [
    ...new Set(rows.filter((row) => row.side === side).map((row) => row.staff)),
  ].join(' / ');
}
</script>

<template>
  <p>{{ t('splitHint') }}</p>
  <table class="w-full text-left">
    <thead class="bg-muted">
      <tr>
        <th>{{ t('record') }}</th>
        <th>{{ t('time') }}</th>
        <th v-for="side in ['FROM', 'TO']" :key="side">
          {{ t('owner') }} {{ numbers(rows, side) }}
        </th>
      </tr>
    </thead>
    <tbody class="divide-y">
      <tr v-for="(row, i) in rows" :key="row.key">
        <td>
          <template v-if="row.label">{{ row.label }}</template>
          <template v-else
            >{{ row.account ? t('account') : t('job') }}
            {{ row.account || i + 1 }}</template
          >
          <p
            v-if="chosen[row.key] && chosen[row.key] !== row.side"
            role="alert"
            class="text-red-600"
          >
            {{ $t('personnelMerge.wrong', { staff: row.staff }) }}
          </p>
        </td>
        <td>
          {{ row.job && workPeriod(row.job, $t('personnelDetail.present')) }}
        </td>
        <td v-for="side in ['FROM', 'TO']" :key="side">
          <a-radio
            :name="row.key"
            :checked="chosen[row.key] === side"
            :aria-label="t('owner') + numbers(rows, side)"
            @change="chosen[row.key] = side"
          />
        </td>
      </tr>
    </tbody>
  </table>
  <p>{{ t('splitAfter') }}</p>
</template>

<style scoped>
/* 逐行对齐原属选项。 */
th,
td {
  padding: 12px 8px;
}
</style>
