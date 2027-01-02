<script setup lang="ts">
// 更多页的一行：名称、一句说明、向右的箭头，整行都能点。
import { OsIcon } from '#/components/os';

defineProps<{
  /** 一句说明。 */
  hint?: string;
  /** 页面名称。 */
  name: string;
  /** 页面地址。 */
  to: string;
}>();
</script>
<template>
  <li>
    <RouterLink :to="to" class="more-link">
      <b>{{ name }}</b>
      <span v-if="hint">{{ hint }}</span>
      <OsIcon name="right" small />
    </RouterLink>
  </li>
</template>
<style scoped>
.more-link {
  display: flex;
  gap: var(--os-s3);
  align-items: center;
  min-height: var(--os-ctl);
  color: var(--os-ink);

  &:hover b {
    text-decoration: underline;
  }
}

.more-link b {
  font-weight: var(--os-w-medium);
}

.more-link span {
  color: var(--os-ink-2);
}

.more-link :deep(.os-icon) {
  margin-left: auto;
}

li + li {
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
