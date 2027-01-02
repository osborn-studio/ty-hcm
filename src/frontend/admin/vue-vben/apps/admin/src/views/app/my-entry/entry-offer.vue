<script setup lang="ts">
// 用工安排只有已获权的名称和展示值，不接受编辑。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsCard, OsFacts } from '#/components/os';

import { entryLabel } from './shared/labels';

const props = defineProps<{
  handler?: string; // 经办人名称
  rows: { key: string; value: string }[]; // 本单的可见安排
}>();
const facts = computed(() =>
  props.rows.map((row) => ({ ...row, label: entryLabel(row.key) })),
);
</script>

<template>
  <OsCard v-if="rows.length > 0" :title="$t('myEntry.offer')">
    <!-- 只列后台给了的项目，没给的不写。 -->
    <OsFacts :rows="facts" />
    <p class="entry-offer-note">{{ $t('myEntry.offerNote') }} {{ handler }}</p>
  </OsCard>
</template>

<style scoped>
.entry-offer-note {
  margin: var(--os-s2) 0 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
