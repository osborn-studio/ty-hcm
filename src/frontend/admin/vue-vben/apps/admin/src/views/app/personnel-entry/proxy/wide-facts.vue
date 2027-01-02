<script setup lang="ts">
// 宽面板里的资料栏分成几列，名称和内容挨得近，手机上仍是一列。
import type { OsFact } from '../../../../components/os/os-facts.vue';

import OsFacts from '../../../../components/os/os-facts.vue';

defineProps<{
  rows: readonly OsFact[]; // 按顺序列出的资料
}>();
</script>

<template>
  <OsFacts class="wide-facts" :rows="rows">
    <!-- 需要按钮等自定义内容的项目照原样转给资料栏。 -->
    <template v-for="(_, name) in $slots" :key="name" #[name]="scope">
      <slot :name="name" v-bind="scope ?? {}"></slot>
    </template>
  </OsFacts>
</template>

<style scoped>
/* 放得下几列就排几列 */
.wide-facts {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 300px), 1fr));
  column-gap: var(--os-s6);
}

/* 并排几列时内容紧跟名称，免得和下一列的名称连在一起。 */
.wide-facts > :deep(div) {
  align-items: baseline;

  @media (width > 760px) {
    justify-content: flex-start;
  }
}

/* 名称等宽，内容对齐 */
.wide-facts :deep(dt) {
  @media (width > 760px) {
    width: 7em;
  }
}

.wide-facts :deep(dd) {
  @media (width > 760px) {
    text-align: left;
  }
}
</style>
