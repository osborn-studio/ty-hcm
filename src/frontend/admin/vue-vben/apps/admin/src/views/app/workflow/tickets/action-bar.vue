<script setup lang="ts">
// 填写页底部的办理栏：内容长时也一直看得见，左边写提醒，右边放按钮。
defineOptions({ name: 'ActionBar' });
</script>
<template>
  <footer class="action-bar">
    <div class="action-bar-hint"><slot name="hint"></slot></div>
    <slot></slot>
  </footer>
</template>
<style scoped>
/* 手机上提醒单独一行，按钮平分宽度。 */
@media (width <= 760px) {
  .action-bar-hint {
    flex-basis: 100%;
  }

  .action-bar-hint:empty {
    display: none;
  }

  .action-bar > :deep(.ant-btn) {
    flex: 1;
  }
}

.action-bar {
  position: sticky;
  bottom: 0;
  z-index: 2;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
  padding: var(--os-s3) var(--os-s4);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

.action-bar-hint {
  flex: 1;
  min-width: 0;
}
</style>
