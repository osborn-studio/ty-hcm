<script setup lang="ts">
// 本页分段：外观与公共分段按钮一致，每一项多带测试编号和不可点状态。
defineProps<{
  active: string; // 当前分段
  disabled?: boolean; // 正在读取时不能切换
  label: string; // 这一组的名字，读屏用
  options: readonly { count?: string; key: string; label: string }[]; // 可选分段
}>();
defineEmits<{ choose: [key: string] }>();
</script>
<template>
  <div :aria-label="label" class="work-tabs" role="group">
    <button
      v-for="item in options"
      :key="item.key"
      :aria-pressed="active === item.key"
      :data-testid="`work-tab-${item.key}`"
      :disabled="disabled"
      type="button"
      @click="$emit('choose', item.key)"
    >
      {{ item.label }}
      <span
        v-if="item.count !== undefined"
        :data-testid="item.key === 'pending' ? 'workflow-pending' : undefined"
        v-text="item.count"
      ></span>
    </button>
  </div>
</template>
<style scoped>
/* 手机上放不下时自己横向滑，不撑宽页面。 */
.work-tabs {
  display: inline-flex;
  max-width: 100%;
  overflow-x: auto;
  scrollbar-width: none;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}

.work-tabs button {
  display: flex;
  flex: none;
  gap: 6px;
  align-items: center;
  min-width: 44px;
  height: var(--os-ctl-s);
  padding: 0 var(--os-s3);
  color: var(--os-ink-2);
  white-space: nowrap;
  background: var(--os-surface);

  &:hover {
    background: var(--os-hover);
  }

  &:focus-visible {
    outline-offset: -4px;
  }

  &[aria-pressed='true'] {
    font-weight: var(--os-w-bold);
    color: var(--os-action);
    background: var(--os-selected);
  }
}

.work-tabs button + button {
  border-left: var(--os-bw) solid var(--os-line);
}
</style>
