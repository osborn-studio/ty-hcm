<script setup lang="ts">
// 用工安排只有已获权的名称和展示值，不接受编辑。
import { $t } from '@vben/locales';

import { entryLabel } from './shared/labels';

defineProps<{
  handler?: string; // 经办人名称
  rows: { key: string; value: string }[]; // 本单的可见安排
}>();
</script>

<template>
  <a-card v-if="rows.length > 0" :bordered="false">
    <template #title>
      {{ $t('myEntry.offer') }}
      <small class="text-muted-foreground ml-2 font-normal">
        {{ $t('myEntry.offerNote') }} {{ handler }}
      </small>
    </template>
    <dl class="offer">
      <div v-for="row in rows" :key="row.key">
        <dt>{{ entryLabel(row.key) }}</dt>
        <dd>{{ row.value }}</dd>
      </div>
    </dl>
  </a-card>
</template>
