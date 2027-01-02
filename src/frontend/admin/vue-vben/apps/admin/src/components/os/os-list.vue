<script setup lang="ts">
// 清单用列表标签，读屏会先报有几项。
defineProps<{
  /** 清单名称，读屏用。 */
  label: string;
}>();
</script>
<template>
  <ul :aria-label="label" class="os-list">
    <slot></slot>
  </ul>
</template>
<style scoped>
.os-list {
  padding: 0;
  margin: 0;
  list-style: none;
}
</style>
