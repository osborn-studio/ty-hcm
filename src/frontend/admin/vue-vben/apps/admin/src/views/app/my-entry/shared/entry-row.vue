<script setup lang="ts">
// 一份资料占一行：名称、情况、一个动作。手机上动作放不下就排到文字下面。
import { OsRow } from '#/components/os';

defineProps<{ name: string }>(); // 缺项跳转按这个名字找到这一行
</script>

<template>
  <OsRow class="entry-row" :data-entry="name" tabindex="-1">
    <slot></slot>
    <template v-if="$slots.meta" #meta><slot name="meta"></slot></template>
    <template v-if="$slots.action" #action>
      <slot name="action"></slot>
    </template>
  </OsRow>
</template>

<style scoped>
.entry-row {
  /* 跳过来时不被页头和底部按钮盖住。 */
  scroll-margin: 96px 0 120px;

  @media (width <= 760px) {
    flex-wrap: wrap;
    padding: var(--os-s3) 0;
  }
}

/* 文字至少占 140 宽，按钮放不下就换到下一行。 */
.entry-row > :deep(.os-row-body) {
  @media (width <= 760px) {
    flex-basis: 140px;
  }
}

.entry-row > :deep(.os-row-action) {
  @media (width <= 760px) {
    flex: 0 1 auto;
    max-width: 100%;
  }
}

/* 原图链接和文字对齐，手机上留够点击高度。 */
.entry-row :deep(.os-row-meta .ant-btn-link) {
  height: auto;
  min-height: 32px;
  padding: 0;
  font-size: var(--os-t-sm);

  @media (width <= 760px) {
    min-height: 44px;
  }
}
</style>
