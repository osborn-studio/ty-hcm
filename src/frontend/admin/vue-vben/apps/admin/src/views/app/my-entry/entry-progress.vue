<script setup lang="ts">
// 进度条：已交几项、一共几项，数字和长度一起显示。
import { computed } from 'vue';

import { text } from './words';

const props = defineProps<{
  done: number; // 已交项数
  total: number; // 必交总数
}>();
// 没有必交项时不画长度，避免除以 0。
const width = computed(
  () => `${props.total ? (props.done / props.total) * 100 : 0}%`,
);
</script>

<template>
  <div class="entry-progress">
    <div
      :aria-label="text('progress')"
      :aria-valuemax="total"
      aria-valuemin="0"
      :aria-valuenow="done"
      :aria-valuetext="`${done}/${total}`"
      class="entry-progress-track"
      role="progressbar"
    >
      <i :style="{ width }"></i>
    </div>
    <strong aria-hidden="true">{{ done }}/{{ total }}</strong>
  </div>
</template>

<style scoped>
/* 进度条占满剩下的宽度，数字在右边。 */
.entry-progress {
  display: flex;
  gap: var(--os-s3);
  align-items: center;
}

.entry-progress-track {
  flex: 1;
  height: 10px;
  overflow: hidden;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-sm);
}

/* 已交的部分用深色，不用蓝色，蓝色只表示能点。 */
.entry-progress-track i {
  display: block;
  height: 100%;
  background: var(--os-ink);
}
</style>
