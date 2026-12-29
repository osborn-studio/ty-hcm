<script setup lang="ts">
// 图46至48提交前逐项确认兼职和支援的截止日期。
import type { Employee } from './issue';

import { computed } from 'vue';

import { endings } from './issue';
import { t } from './presentation';

const props = defineProps<{ day: string; employee: Employee }>(); // 申请中的末日
const rows = computed(() => endings(props.employee, props.day));
</script>
<template>
  <section v-if="rows.length > 0" class="bg-muted mt-3 rounded-md p-3">
    <h3 class="font-medium">{{ t('assignments') }}</h3>
    <p class="text-muted-foreground my-1">{{ t('endsHint') }}</p>
    <p v-for="(row, i) in rows" :key="i" class="flex gap-3">
      <span>{{ t(row.kind) }}</span>
      <span>{{ row.name }}</span>
      <span>{{ t('until', { day: row.until }) }}</span>
    </p>
  </section>
</template>
