<script setup lang="ts">
// 按获权资料构造对照表，单侧没有值时不推测原因。
import { computed } from 'vue';

import { $t } from '@vben/locales';

interface Comparison {
  label: string; // 资料名称
  before?: string; // 原值或最新值
  after?: string; // 拟变更值
}
const props = defineProps<{
  conflict?: boolean; // 冲突时并列显示草稿
  rows: Comparison[]; // 按业务顺序传入
}>();
const shown = computed(() =>
  props.rows.filter(
    (row) => row.before !== undefined || row.after !== undefined,
  ),
);
</script>

<template>
  <table
    v-if="shown.length > 0"
    class="w-full table-fixed break-words text-left"
  >
    <thead class="bg-muted">
      <tr>
        <th class="px-3 py-2">{{ $t('personnel.item') }}</th>
        <th class="px-3 py-2">
          {{ $t(conflict ? 'personnel.latest' : 'personnel.before') }}
        </th>
        <th class="px-3 py-2">
          {{ $t(conflict ? 'personnel.draft' : 'personnel.after') }}
        </th>
      </tr>
    </thead>
    <!-- 使用文本插值保留用户填写的换行和原样金额。 -->
    <tbody class="divide-border divide-y whitespace-pre-wrap">
      <tr v-for="(row, i) in shown" :key="i">
        <th scope="row" class="px-3 py-2 font-normal">{{ row.label }}</th>
        <td class="px-3 py-2">{{ row.before }}</td>
        <td
          class="px-3 py-2"
          :class="{ 'text-primary': row.after !== row.before }"
        >
          {{ row.after }}
        </td>
      </tr>
    </tbody>
  </table>
</template>
