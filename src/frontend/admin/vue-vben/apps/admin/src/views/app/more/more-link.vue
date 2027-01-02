<script setup lang="ts">
// 更多页的一行：名称、一句说明、向右的箭头，整行都能点。没有地址的是一个动作。
import { OsIcon } from '#/components/os';

defineProps<{
  /** 一句说明。 */
  hint?: string;
  /** 页面或动作的名称。 */
  name: string;
  /** 页面地址，动作不给。 */
  to?: string;
}>();
defineEmits<{ choose: [] }>();
</script>
<template>
  <li>
    <RouterLink v-if="to" :to="to" class="more-link">
      <b>{{ name }}</b>
      <span v-if="hint">{{ hint }}</span>
      <OsIcon name="right" small />
    </RouterLink>
    <button v-else class="more-link" type="button" @click="$emit('choose')">
      <b>{{ name }}</b>
      <OsIcon name="right" small />
    </button>
  </li>
</template>
<style scoped>
.more-link {
  display: flex;
  gap: var(--os-s3);
  align-items: center;
  width: 100%;
  min-height: var(--os-ctl);
  padding: 0;
  color: var(--os-ink);
  text-align: left;
  background: none;
  border: 0;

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
