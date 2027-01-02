<script setup lang="ts">
// 装饰图标，不给读屏读出。意思要靠旁边的文字。
import { icons, type OsIconName } from './icons';

defineProps<{
  /** 图标名。 */
  name: OsIconName;
  /** 放在小字旁边时用小号。 */
  small?: boolean;
}>();
</script>
<template>
  <svg
    aria-hidden="true"
    class="os-icon"
    :class="{ 'os-icon-small': small }"
    viewBox="0 0 20 20"
  >
    <path :d="icons[name]" />
  </svg>
</template>
<style scoped>
.os-icon {
  flex: none;
  width: 20px;
  height: 20px;
  fill: none;
  stroke: currentcolor;
  stroke-linecap: round;
  stroke-linejoin: round;
  stroke-width: 1.7;
}

.os-icon-small {
  width: 16px;
  height: 16px;
}
</style>
