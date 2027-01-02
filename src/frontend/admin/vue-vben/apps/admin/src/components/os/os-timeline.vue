<script setup lang="ts">
// 时间线：左边日期、右边事情。历史记录按生效日期排，不覆盖以前的。
defineProps<{
  /** 这段记录的名字，读屏用。 */
  label: string;
  /** 已排好顺序的记录。 */
  rows: readonly {
    key: number | string;
    note?: string;
    text: string;
    time: string;
  }[];
}>();
</script>
<template>
  <ol :aria-label="label" class="os-timeline">
    <li v-for="row in rows" :key="row.key">
      <time>{{ row.time }}</time>
      <div>
        <slot :row="row">
          <div>{{ row.text }}</div>
          <p v-if="row.note">{{ row.note }}</p>
        </slot>
      </div>
    </li>
  </ol>
</template>
<style scoped>
.os-timeline {
  padding: 0;
  margin: 0;
  list-style: none;
}

.os-timeline li {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: var(--os-s1) var(--os-s4);
  padding: var(--os-s3) 0;
  overflow-wrap: anywhere;
  border-bottom: var(--os-bw) solid var(--os-line);
}

.os-timeline li:last-child {
  border-bottom: 0;
}

.os-timeline time,
.os-timeline p {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 日期不折成两行。 */
.os-timeline time {
  padding-top: 2px;
  white-space: nowrap;
}
</style>
