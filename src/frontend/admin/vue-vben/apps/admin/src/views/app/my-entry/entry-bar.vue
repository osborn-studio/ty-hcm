<script setup lang="ts">
// 页面底部的主要操作。滚动时一直看得到，给手机底栏和输入法让出位置。
import { computed } from 'vue';

import { useKeyboardInset } from './keyboard';

const inset = useKeyboardInset();
const style = computed(() => ({ '--entry-keyboard': `${inset.value}px` }));
</script>

<template>
  <div class="entry-bar" :style="style">
    <!-- 还没保存、还差几项这类说明放在按钮上面。 -->
    <div v-if="$slots.note" class="entry-bar-note">
      <slot name="note"></slot>
    </div>
    <div class="entry-bar-actions"><slot></slot></div>
  </div>
</template>

<style scoped>
/* 这一页自己滚动，底边已经在手机底栏上面，这里贴着底边就行。
   输入法从屏幕最下面量起，要先减掉底栏的高度。 */
.entry-bar {
  position: sticky;
  bottom: max(0px, var(--entry-keyboard, 0px) - var(--os-tabbar, 0px));
  z-index: 2;
  padding: var(--os-s3) 0;
  background: var(--os-bg);
  border-top: var(--os-bw) solid var(--os-line);
}

.entry-bar-note {
  padding-bottom: var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.entry-bar-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

/* 手机上主按钮占满剩下的宽度，旁边最多一个次要按钮。 */
.entry-bar-actions > :deep(.ant-btn-primary),
.entry-bar-actions > :deep(.entry-bar-main) {
  @media (width <= 760px) {
    flex: 1;
  }
}
</style>
