<script setup lang="ts">
// 宽屏按宽度分几列的资料栏，内容紧跟项目名。核验和到岗共用。
import type { OsFact } from '../../../../components/os/os-facts.vue';

import OsFacts from '../../../../components/os/os-facts.vue';

defineProps<{
  rows: readonly OsFact[]; // 按顺序列出的资料
}>();
</script>
<template>
  <OsFacts class="fact-grid" :rows="rows">
    <!-- 个别项目要放「查看」，插槽原样交给里面。 -->
    <template v-for="(_, name) in $slots" :key="name" #[name]="slot">
      <slot :name="name" v-bind="slot ?? {}"></slot>
    </template>
  </OsFacts>
</template>
<style scoped>
.fact-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  column-gap: var(--os-s6);
}

/* 宽屏上项目名等宽、内容靠左，不用横着找。手机上仍是左右两端。 */
.fact-grid.os-facts :deep(> div) {
  @media (width > 760px) {
    justify-content: flex-start;
  }
}

.fact-grid.os-facts :deep(dt) {
  @media (width > 760px) {
    width: 7em;
  }
}

.fact-grid.os-facts :deep(dd) {
  @media (width > 760px) {
    text-align: left;
  }
}
</style>
