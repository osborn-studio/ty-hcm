<script setup lang="ts" generic="T extends number | string">
// 分段按钮：一组互斥的筛选，蓝色只表示当前选中。放不下时自己横向滑，不撑宽页面。
defineProps<{
  /** 这一组的名字，读屏用。 */
  label: string;
  /** 当前选中的值。 */
  modelValue: T;
  /** 可选项，可带数量。 */
  options: readonly { count?: number; label: string; value: T }[];
}>();
defineEmits<{ 'update:modelValue': [value: T] }>();
</script>
<template>
  <div :aria-label="label" class="os-segment" role="group">
    <button
      v-for="option in options"
      :key="option.value"
      :aria-pressed="option.value === modelValue"
      type="button"
      @click="$emit('update:modelValue', option.value)"
    >
      {{ option.label }}
      <span v-if="option.count !== undefined">{{ option.count }}</span>
    </button>
  </div>
</template>
<style scoped>
.os-segment {
  display: inline-flex;
  max-width: 100%;
  overflow-x: auto;
  scrollbar-width: none;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}

.os-segment button {
  display: flex;
  flex: none;
  gap: 6px;
  align-items: center;
  min-width: 44px;
  height: calc(var(--os-ctl) - 2px);
  padding: 0 var(--os-s4);
  color: var(--os-ink-2);
  white-space: nowrap;
  background: var(--os-surface);

  /* 手机上点击区补足 44。 */
  @media (width <= 760px) {
    height: var(--os-ctl);
    padding: 0 var(--os-s3);
  }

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

.os-segment button + button {
  border-left: var(--os-bw) solid var(--os-line);
}
</style>
