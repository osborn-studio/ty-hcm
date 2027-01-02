<script setup lang="ts">
// 页面里的提醒条：图形加文字加底色。出错时立即读出。
import type { OsIconName } from './icons';

import OsIcon from './os-icon.vue';

withDefaults(
  defineProps<{
    /** 问题、留意、正常、说明四种。 */
    kind?: 'bad' | 'good' | 'note' | 'warn';
  }>(),
  { kind: 'note' },
);

// 与状态组件用同一组图形。
const shapes: Record<'bad' | 'good' | 'note' | 'warn', OsIconName> = {
  bad: 'bad',
  good: 'done',
  note: 'note',
  warn: 'warn',
};
</script>
<template>
  <div
    class="os-notice"
    :class="`os-notice-${kind}`"
    :role="kind === 'bad' ? 'alert' : undefined"
  >
    <OsIcon :name="shapes[kind]" small />
    <div class="os-notice-text"><slot></slot></div>
    <slot name="action"></slot>
  </div>
</template>
<style scoped>
.os-notice {
  display: flex;
  gap: var(--os-s2);
  align-items: flex-start;
  padding: var(--os-s3);
  font-size: var(--os-t-sm);
  color: var(--os-ink);
  background: var(--os-note-soft);
  border-radius: var(--os-r-md);
}

.os-notice > svg {
  margin-top: 3px;
}

.os-notice-text {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}

.os-notice-bad {
  background: var(--os-bad-soft);
}

.os-notice-bad > svg {
  color: var(--os-bad);
}

.os-notice-warn {
  background: var(--os-warn-soft);
}

.os-notice-warn > svg {
  color: var(--os-warn);
}
</style>
