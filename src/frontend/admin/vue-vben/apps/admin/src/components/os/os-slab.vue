<script setup lang="ts">
// 「先做这件」蓝块。整页只放一块，写清先做什么、为什么，动作放在插槽里。
defineProps<{
  /** 上面一行小字。 */
  eyebrow?: string;
  /** 为什么先做。 */
  reason?: string;
  /** 先做哪件。 */
  title: string;
}>();
</script>
<template>
  <section class="os-slab">
    <p v-if="eyebrow">{{ eyebrow }}</p>
    <h2>{{ title }}</h2>
    <p v-if="reason" class="os-slab-reason">{{ reason }}</p>
    <div v-if="$slots.default" class="os-slab-actions"><slot></slot></div>
  </section>
</template>
<style scoped>
.os-slab {
  padding: 20px var(--os-s5);
  color: var(--os-on-slab);
  background: var(--os-slab);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s4);
  }
}

.os-slab p {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-on-slab-2);
}

.os-slab h2 {
  margin: var(--os-s2) 0 var(--os-s1);
  font-size: var(--os-t-2xl);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
  overflow-wrap: anywhere;
}

.os-slab .os-slab-reason {
  max-width: 60ch;
  font-size: var(--os-t-md);
}

.os-slab-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  margin-top: var(--os-s4);
}

/* 蓝底上的按钮反过来：主按钮白底蓝字，次要按钮只有边框。 */
.os-slab-actions :deep(.ant-btn) {
  color: var(--os-on-slab);
  background: transparent;
  border-color: var(--os-slab-line);
}

.os-slab-actions :deep(.ant-btn-primary) {
  color: var(--os-slab);
  background: var(--os-on-slab);
  border-color: var(--os-on-slab);
}

/* 蓝底上的焦点框用白色，深色下用深色。 */
.os-slab-actions :deep(.ant-btn:focus-visible) {
  outline-color: var(--os-on-slab) !important;
}
</style>
