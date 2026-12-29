<script setup lang="ts">
// 两份档案并列并双侧标黄，核实人不能误把保留方向当作资料变更。
import type { RecordLine } from './pair';
import type { Context } from './review';

import { computed } from 'vue';

import { PersonnelTag } from '../shared';
import { comparison, text as t } from './display';

const props = defineProps<{
  context?: Context; // 仅草稿建好后提供受控原件
  here: RecordLine; // 从详情打开
  other: RecordLine; // 名册中选择
}>();
const rows = computed(() => comparison(props.here, props.other, props.context));
</script>

<template>
  <table class="w-full table-fixed break-words text-left">
    <thead class="bg-muted">
      <tr>
        <th class="w-28"></th>
        <th>{{ t('here') }}</th>
        <th>{{ t('other') }}</th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="row in rows" :key="row.key">
        <th class="bg-muted font-normal">{{ t(row.key) }}</th>
        <td
          v-for="side in ['left', 'right'] as const"
          :key="side"
          class="whitespace-pre-line"
          :class="{ 'bg-amber-50 text-slate-900': row.left !== row.right }"
        >
          <PersonnelTag
            v-if="row.key === 'status'"
            group="status"
            :value="row[side]"
          />
          <template v-else>{{ row[side] }}</template>
        </td>
      </tr>
    </tbody>
  </table>
  <p class="text-muted-foreground mt-1 text-sm">{{ t('diff') }}</p>
</template>

<style scoped>
/* 按图 38 留出三列的对照间距。 */
td,
th {
  padding: 9px 12px;
  border: 1px solid hsl(var(--border));
}
</style>
