<script setup lang="ts">
// 一行两层：第一行名称，第二行状态和说明。右边只放一个动作，其余进详情。
defineOptions({ name: 'OsRow' });
</script>
<template>
  <li class="os-row">
    <div class="os-row-body">
      <div class="os-row-title"><slot></slot></div>
      <div v-if="$slots.meta" class="os-row-meta">
        <slot name="meta"></slot>
      </div>
    </div>
    <div v-if="$slots.action" class="os-row-action">
      <slot name="action"></slot>
    </div>
  </li>
</template>
<style scoped>
.os-row {
  display: flex;
  gap: var(--os-s3);
  align-items: center;
  min-height: var(--os-row);
  padding: var(--os-s2) 0;
  border-bottom: var(--os-bw) solid var(--os-line);
}

.os-row:last-child {
  border-bottom: 0;
}

.os-row-body {
  flex: 1;
  min-width: 0;
}

.os-row-title {
  font-weight: var(--os-w-medium);
  overflow-wrap: anywhere;
}

.os-row-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s3);
  align-items: center;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.os-row-action {
  flex: none;
}
</style>
