<script setup lang="ts">
// 只生成有值的单元格和分区，不为不可见字段留下标题。
import { computed } from 'vue';

import { display, t } from './labels';

const props = defineProps<{
  title?: string; // 分区标题
  values: Record<string, boolean | number | string | undefined>; // 已按业务用途挑选的字段
}>();
const items = computed(() =>
  Object.entries(props.values)
    .map(([key, value]) => ({ key, text: display(key, value) }))
    .filter((item) => item.text),
);
</script>

<template>
  <section v-if="items.length > 0">
    <h3 v-if="title" class="mb-3 font-semibold">{{ t(title) }}</h3>
    <a-descriptions bordered size="small" :column="2">
      <a-descriptions-item
        v-for="item in items"
        :key="item.key"
        :label="t(item.key)"
      >
        <span class="whitespace-pre-wrap break-all">{{ item.text }}</span>
      </a-descriptions-item>
    </a-descriptions>
  </section>
</template>
