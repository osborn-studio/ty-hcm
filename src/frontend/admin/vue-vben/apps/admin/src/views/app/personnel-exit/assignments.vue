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
  <section v-if="rows.length > 0" class="assignments">
    <h3>{{ t('assignments') }}</h3>
    <p>{{ t('endsHint') }}</p>
    <ul>
      <li v-for="(row, i) in rows" :key="i">
        {{ t(row.kind) }} {{ row.name }} {{ t('until', { day: row.until }) }}
      </li>
    </ul>
  </section>
</template>
<style scoped>
.assignments {
  padding: var(--os-s3) var(--os-s4);
  margin-top: var(--os-s3);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

.assignments h3 {
  margin: 0;
  font-size: var(--os-t-md);
  font-weight: var(--os-w-bold);
}

.assignments p {
  margin: 2px 0 var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.assignments ul {
  padding-left: 20px;
  margin: 0;
  list-style: disc;
}
</style>
