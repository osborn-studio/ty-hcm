<script setup lang="ts">
// 去别的页面的文字链接。下划线表示可点，蓝色留给主按钮。
defineProps<{
  /** 去哪个页面。 */
  to: { name: string } | string;
}>();
</script>
<template>
  <RouterLink class="plain-link" :to="to"><slot></slot></RouterLink>
</template>
<style scoped>
.plain-link {
  display: inline-flex;
  align-items: center;
  min-height: 32px;
  color: var(--os-ink);
  text-decoration: underline;
  text-underline-offset: 4px;

  @media (width <= 760px) {
    min-width: 44px;
    min-height: 44px;
  }
}
</style>
