<script setup lang="ts">
// 状态永远是图形加文字加颜色。红色只表示逾期和出错，棕黄只表示快到期，完成用灰色对勾。
import type { OsIconName } from './icons';

import { computed } from 'vue';

import OsIcon from './os-icon.vue';

const props = withDefaults(
  defineProps<{
    /** 问题、留意、正常、说明四种。 */
    kind?: 'bad' | 'good' | 'note' | 'warn';
  }>(),
  { kind: 'note' },
);

// 每种状态对应一个形状，不看颜色也能分清。
const shapes: Record<typeof props.kind, OsIconName> = {
  bad: 'bad',
  good: 'done',
  note: 'note',
  warn: 'warn',
};
const shape = computed(() => shapes[props.kind]);
</script>
<template>
  <span class="os-status" :class="`os-status-${kind}`">
    <OsIcon :name="shape" small /><slot></slot>
  </span>
</template>
<style scoped>
.os-status {
  display: inline-flex;
  gap: var(--os-s1);
  align-items: center;
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-note);
}

.os-status-bad {
  color: var(--os-bad);
}

.os-status-warn {
  color: var(--os-warn);
}

.os-status-good {
  color: var(--os-good);
}
</style>
