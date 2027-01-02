<script setup lang="ts">
// 还差哪几项。平时收起，核对时打开，点一项直接跳过去。
import { $t } from '@vben/locales';

import { entryLabel } from './shared/labels';

defineProps<{
  keys: string[]; // 缺的内容
  open: boolean; // 本人已经走到核对或提交
}>();
defineEmits<{ go: [key: string] }>();
</script>

<template>
  <details v-if="keys.length > 0" class="entry-missing" :open="open">
    <summary>
      {{ $t('myEntry.missingList', { count: keys.length }) }}
    </summary>
    <!-- 每一项是一个按钮，点了跳到那一项。 -->
    <div class="entry-missing-items">
      <a-button v-for="key in keys" :key="key" @click="$emit('go', key)">
        {{ entryLabel(key) }}
      </a-button>
    </div>
  </details>
</template>

<style scoped>
.entry-missing {
  padding: 0 var(--os-s3);
  background: var(--os-note-soft);
  border-radius: var(--os-r-md);
}

/* 整行都能点开。 */
.entry-missing summary {
  min-height: 44px;
  padding: var(--os-s3) 0;
  font-size: var(--os-t-sm);
  cursor: pointer;
}

.entry-missing-items {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  padding-bottom: var(--os-s3);
}
</style>
