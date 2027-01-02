<script setup lang="ts">
// 一组「名称：内容」，沿用公共资料栏。内容是对方自报的，一律当纯文字显示。
import { computed } from 'vue';

import { OsFacts } from '#/components/os';

const props = defineProps<{
  rows: {
    label: string;
    note?: string; // 内容的来源说明，连同括号，例如（对方自报）
    value: string;
  }[];
}>();
// 名称在一组里不重复，直接当编号。
const facts = computed(() =>
  props.rows.map((row) => ({ ...row, key: row.label })),
);
</script>

<template>
  <OsFacts :rows="facts">
    <template v-for="row in facts" :key="row.key" #[row.key]>
      <!-- 单独隔开，内容里改变方向的字符影响不到旁边的说明。 -->
      <bdi>{{ row.value }}</bdi>
      <!-- 说明整个换到下一行，它和前面的内容都不从中间断开。 -->
      <span v-if="row.note" class="facts-note">{{ row.note }}</span>
    </template>
  </OsFacts>
</template>
<style scoped>
.facts-note {
  display: inline-block;
  margin-inline-start: var(--os-s1);
  color: var(--os-ink-2);
  white-space: nowrap;
}
</style>
