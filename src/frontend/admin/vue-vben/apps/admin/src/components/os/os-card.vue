<script setup lang="ts">
// 一块内容：标题、数量、右上角一个链接或小按钮，下面是内容。
import { useId } from 'vue';

defineProps<{
  /** 标题旁边的数量或进度。 */
  count?: number | string;
  /** 这一块的名字。 */
  title: string;
}>();

const id = useId();
</script>
<template>
  <section :aria-labelledby="id" class="os-card">
    <header class="os-card-head">
      <h2 :id="id">{{ title }}</h2>
      <span v-if="count !== undefined" class="os-card-count">{{ count }}</span>
      <div v-if="$slots.extra" class="os-card-extra">
        <slot name="extra"></slot>
      </div>
    </header>
    <slot></slot>
  </section>
</template>
<style scoped>
.os-card {
  min-width: 0;
  padding: var(--os-s4) 20px;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s3) var(--os-s4);
  }
}

.os-card-head {
  display: flex;
  gap: var(--os-s2);
  align-items: baseline;
  padding-bottom: var(--os-s2);
}

.os-card-head h2 {
  margin: 0;
  font-size: 16px;
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
}

.os-card-count {
  color: var(--os-ink-2);
}

.os-card-extra {
  margin-left: auto;
}
</style>
