<script setup lang="ts">
// 按获权资料构造对照表，单侧没有值时写明没有记录，不推测原因。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import OsChange from '../../../../components/os/os-change.vue';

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
  <!-- 保留用户填写的换行和原样金额。 -->
  <OsChange
    v-if="shown.length > 0 && !conflict"
    class="whitespace-pre-wrap"
    :rows="shown"
  />
  <!-- 两人同时改过时表头要写清哪一列是别人的。 -->
  <table v-else-if="shown.length > 0" class="personnel-compare">
    <thead>
      <tr>
        <th scope="col">{{ $t('personnel.item') }}</th>
        <th scope="col">{{ $t('personnel.latest') }}</th>
        <th scope="col">{{ $t('personnel.draft') }}</th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="(row, i) in shown" :key="i">
        <th scope="row">{{ row.label }}</th>
        <td>{{ row.before || $t('os.none') }}</td>
        <td :class="{ 'personnel-compare-new': row.after !== row.before }">
          {{ row.after || $t('os.none') }}
        </td>
      </tr>
    </tbody>
  </table>
</template>

<style scoped>
/* 与变化表同一外观，只有表头不同。 */
.personnel-compare {
  width: 100%;
  table-layout: fixed;
  border-spacing: 0;
  border-collapse: separate;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}

.personnel-compare th,
.personnel-compare td {
  padding: 10px var(--os-s3);
  text-align: left;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  vertical-align: top;
}

.personnel-compare thead th:first-child {
  width: 28%;
}

.personnel-compare th {
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
}

.personnel-compare tbody td,
.personnel-compare tbody th {
  border-top: var(--os-bw) solid var(--os-line);
}

.personnel-compare .personnel-compare-new {
  font-weight: var(--os-w-bold);
}
</style>
