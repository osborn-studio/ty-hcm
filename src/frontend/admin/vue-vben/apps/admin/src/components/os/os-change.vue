<script setup lang="ts">
// 变化表：批准和送审之前先看清会改变什么，最后一行写什么不变。
import { $t } from '@vben/locales';

/** 一项变化。没有值时写「没有记录」。 */
export interface OsChangeRow {
  /** 之后的值。 */
  after?: string;
  /** 现在的值。 */
  before?: string;
  /** 项目名称。 */
  label: string;
}

defineProps<{
  /** 什么不变。 */
  keep?: string;
  /** 会改变的项目。 */
  rows: readonly OsChangeRow[];
}>();
</script>
<template>
  <table class="os-change">
    <thead>
      <tr>
        <th scope="col">{{ $t('os.change.item') }}</th>
        <th scope="col">{{ $t('os.change.before') }}</th>
        <th scope="col">{{ $t('os.change.after') }}</th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="row in rows" :key="row.label">
        <th scope="row">{{ row.label }}</th>
        <td>{{ row.before || $t('os.none') }}</td>
        <td class="os-change-after">{{ row.after || $t('os.none') }}</td>
      </tr>
    </tbody>
    <tfoot v-if="keep">
      <tr>
        <td colspan="3">{{ keep }}</td>
      </tr>
    </tfoot>
  </table>
</template>
<style scoped>
.os-change {
  width: 100%;
  overflow: hidden;
  table-layout: fixed;
  border-spacing: 0;
  border-collapse: separate;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}

.os-change th,
.os-change td {
  padding: 10px var(--os-s3);
  text-align: left;
  overflow-wrap: anywhere;
  vertical-align: top;
}

/* 项目名窄一些，把宽度留给前后两列。 */
.os-change thead th:first-child {
  width: 28%;
}

.os-change th {
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
}

.os-change tbody td,
.os-change tbody th,
.os-change tfoot td {
  border-top: var(--os-bw) solid var(--os-line);
}

.os-change tbody td {
  color: var(--os-ink-2);
}

.os-change tbody .os-change-after {
  font-weight: var(--os-w-bold);
  color: var(--os-ink);
}

.os-change tfoot td {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
  background: var(--os-sunken);
}
</style>
