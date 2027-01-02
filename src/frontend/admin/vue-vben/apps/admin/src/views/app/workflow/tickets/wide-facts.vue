<script setup lang="ts">
// 宽一点的资料栏：放得下就分两列，项目名和内容不会隔得太远。
import type { OsFact } from '#/components/os/os-facts.vue';

import { OsFacts } from '#/components/os';

defineProps<{ rows: readonly OsFact[] }>(); // 按顺序列出的资料
</script>
<template>
  <OsFacts class="wide-facts" :rows="rows" />
</template>
<style scoped>
.wide-facts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  column-gap: var(--os-s7);
}
</style>
