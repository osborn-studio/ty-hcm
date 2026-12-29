<script setup lang="ts">
// 对应花名册、单据列表和工作台，业务页传入获权页签与 Vxe 表格。
import { Page } from '@vben/common-ui';

defineProps<{
  active?: string; // 当前页签
  tabs?: { key: string; label: string }[]; // 页签值和本地化标题
}>();
defineEmits<{ 'update:active': [key: string] }>();
</script>

<template>
  <Page auto-content-height content-class="flex min-w-0 flex-col gap-3">
    <slot name="steps"></slot>
    <slot name="query"></slot>
    <!-- 页签与表格共用一个背景，标题和操作使用表格工具栏。 -->
    <section class="bg-card flex min-h-0 flex-1 flex-col rounded-md">
      <nav
        v-if="tabs?.length"
        class="border-border flex shrink-0 gap-8 overflow-x-auto border-b px-4"
      >
        <button
          v-for="tab in tabs"
          :key="tab.key"
          type="button"
          :aria-pressed="active === tab.key"
          class="whitespace-nowrap border-b-2 pb-2.5 pt-3 focus-visible:outline-offset-[-3px]"
          :class="
            active === tab.key
              ? 'border-primary text-primary font-medium'
              : 'border-transparent'
          "
          @click="$emit('update:active', tab.key)"
        >
          {{ tab.label }}
        </button>
      </nav>
      <div class="min-h-0 flex-1"><slot></slot></div>
    </section>
    <slot name="overlays"></slot>
  </Page>
</template>
