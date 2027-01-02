<script setup lang="ts">
// 识别不改变提交资格，未返回识别内容时不渲染比对区。
import type { EntryData } from './fields';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsNotice } from '#/components/os';

import { entryFields, entryMaterials, entryWarnings } from './fields';
import { entryLabel } from './labels';

const props = defineProps<{ data: EntryData }>(); // 仅传本次有权查看的结果
defineEmits<{ edit: [key: string] }>();
const warnings = computed(() => entryWarnings(props.data));
// 提示必须属于已展示的资料或材料。
const hints = computed(() => {
  const keys = entryFields(props.data).map((row) => row.key);
  for (const row of entryMaterials(props.data))
    keys.push(row.key, row.category);
  return [...new Set(keys)].filter((key) => props.data.hints?.[key]);
});
</script>

<template>
  <OsNotice v-if="warnings.length > 0 || hints.length > 0" role="status">
    <strong>{{ $t('myEntry.check') }}</strong>
    <div v-for="key in hints" :key="key">
      {{ entryLabel(key) }} · {{ data.hints?.[key] }}
    </div>
    <!-- 只有接口同时提供两侧读数时才显示原值。 -->
    <div v-for="row in warnings" :key="row.key" class="entry-recognition-row">
      <strong>{{ entryLabel(row.key) }}</strong>
      <span>{{ $t('myEntry.entered') }} · {{ row.value }}</span>
      <span>{{ $t('myEntry.recognized') }} · {{ row.recognized }}</span>
      <a-button
        v-if="data.allowed.includes(row.key)"
        type="link"
        @click="$emit('edit', row.key)"
      >
        {{ $t('myEntry.edit') }}
      </a-button>
    </div>
    <div>{{ $t('myEntry.advisory') }}</div>
  </OsNotice>
</template>

<style scoped>
.entry-recognition-row {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s4);
  align-items: center;
}
</style>
