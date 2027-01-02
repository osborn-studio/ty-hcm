<script setup lang="ts">
// 面板底部的操作条，单据再长也一直看得到。说明在左，按钮在右。
defineProps<{
  hint?: string; // 现在还不能办理的原因
}>();
</script>

<template>
  <footer class="desk-bar">
    <p v-if="hint" class="desk-bar-hint">{{ hint }}</p>
    <slot></slot>
  </footer>
</template>

<style scoped>
/* 抽屉内容四周留了 12px，往下贴住底边，滚动的内容不会从下面露出来。 */
.desk-bar {
  position: sticky;
  bottom: calc(-1 * var(--os-s3));
  z-index: 1;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
  justify-content: flex-end;
  padding: var(--os-s3) 0;
  background: var(--os-surface);
  border-top: var(--os-bw) solid var(--os-line);
}

.desk-bar-hint {
  flex: 1 1 220px;
  min-width: 0;
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    flex-basis: 100%;
  }
}

/* 手机上按钮平分一行，字多时换行，不把页面撑宽。 */
.desk-bar :deep(:is(.ant-btn, [class*='disabled-compatible-wrapper'])) {
  @media (width <= 760px) {
    flex: 1 1 120px;
    height: auto;
    min-height: var(--os-ctl);
    white-space: normal;
  }
}

/* 停用的按钮外面多一层，里面的按钮要撑满。 */
.desk-bar :deep([class*='disabled-compatible-wrapper'] > .ant-btn) {
  @media (width <= 760px) {
    width: 100%;
  }
}
</style>
