<script setup lang="ts">
// 登录、绑定和等待页共用的开头：一行标题，下面几句说明。
defineProps<{ title: string }>();
</script>

<template>
  <div class="auth-lead">
    <h2>{{ title }}</h2>
    <slot></slot>
  </div>
</template>

<style scoped>
.auth-lead {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
}

/* 比正文大一级，长标题自动换行。 */
.auth-lead h2 {
  margin: 0;
  font-size: var(--os-t-xl);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
  color: var(--os-ink);
  overflow-wrap: anywhere;
}

.auth-lead :deep(> p) {
  margin: 0;
  color: var(--os-ink-2);
  overflow-wrap: anywhere;
}

/* 要先核对的那一句写深一点。 */
.auth-lead :deep(> .auth-lead-key) {
  font-weight: var(--os-w-medium);
  color: var(--os-ink);
}
</style>
