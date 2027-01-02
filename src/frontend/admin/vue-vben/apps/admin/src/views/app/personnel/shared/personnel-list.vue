<script setup lang="ts">
// 对应花名册、单据列表和工作台，业务页传入获权页签与 Vxe 表格。
import { Page } from '@vben/common-ui';
import { $t } from '@vben/locales';

import OsPage from '../../../../components/os/os-page.vue';
import OsSegment from '../../../../components/os/os-segment.vue';

defineProps<{
  active?: string; // 当前页签
  description?: string; // 标题下的一句说明
  tabs?: { key: string; label: string }[]; // 页签值和本地化标题
  title?: string; // 页面标题，不传时由业务页自己写
}>();
defineEmits<{ 'update:active': [key: string] }>();
</script>

<template>
  <Page
    auto-content-height
    :content-class="title ? 'personnel-list p-0' : 'personnel-list'"
  >
    <!-- 有标题时用统一页头，没有标题的页面保持原来的结构。 -->
    <component
      :is="title ? OsPage : 'div'"
      class="personnel-list-body"
      :description="title ? description : undefined"
      :title="title"
    >
      <template v-if="title && $slots.actions" #actions>
        <slot name="actions"></slot>
      </template>
      <template #default>
        <slot name="steps"></slot>
        <slot name="query"></slot>
        <OsSegment
          v-if="tabs?.length"
          class="personnel-list-tabs"
          :label="$t('personnel.tabsLabel')"
          :model-value="active ?? ''"
          :options="tabs.map((tab) => ({ label: tab.label, value: tab.key }))"
          @update:model-value="$emit('update:active', $event)"
        />
        <section class="personnel-list-table"><slot></slot></section>
      </template>
    </component>
    <slot name="overlays"></slot>
  </Page>
</template>

<style scoped>
/* 手机上整页滚动，表格每条排成两三行，不横向滑。 */
@media (width <= 760px) {
  :deep(.personnel-list) {
    height: auto !important;
    overflow: visible !important;
  }

  /* 列名只给读屏，行内靠先后和字重区分。 */
  .personnel-list-table :deep(.vxe-table--header-wrapper) {
    position: absolute;
    width: 1px;
    height: 1px !important;
    overflow: hidden;
    clip-path: inset(50%);
  }

  /* 表格按内容撑开，不再自己滚动。 */
  .personnel-list-table :deep(.vxe-grid),
  .personnel-list-table :deep(.vxe-table--body-wrapper) {
    height: auto !important;
    max-height: none !important;
    overflow: visible !important;
  }

  .personnel-list-table :deep(.vxe-table--body),
  .personnel-list-table :deep(.vxe-table--body tbody) {
    display: block;
    width: 100% !important;
  }

  .personnel-list-table :deep(.vxe-table--body colgroup) {
    display: none;
  }

  /* 第一项是名称，单独一行，其余接着排，放不下就换行。 */
  .personnel-list-table :deep(.vxe-body--row) {
    display: flex;
    flex-wrap: wrap;
    gap: 2px var(--os-s3);
    align-items: center;
    padding: var(--os-s3) var(--os-s4);
    border-bottom: var(--os-bw) solid var(--os-line);
  }

  .personnel-list-table :deep(.vxe-body--column) {
    width: auto !important;
    max-width: 100%;
    height: auto !important;
    padding: 0 !important;
    font-size: var(--os-t-sm);
    color: var(--os-ink-2);
    background: none !important;
  }

  .personnel-list-table :deep(.vxe-body--column:first-child) {
    flex: 1 0 100%;
    font-size: var(--os-t-md);
    font-weight: var(--os-w-bold);
    color: var(--os-ink);
  }

  .personnel-list-table :deep(.vxe-body--column .vxe-cell) {
    width: auto !important;
    max-height: none !important;
    padding: 0;
    white-space: normal;
  }

  /* 没有内容的格子不占间距。 */
  .personnel-list-table :deep(.vxe-body--column:has(.vxe-cell:empty)),
  .personnel-list-table
    :deep(.vxe-body--column:has(.vxe-cell > :empty:only-child)) {
    display: none;
  }

  /* 操作按钮放到最后一行，按钮够大够好点。 */
  .personnel-list-table :deep(.vxe-body--column:has(button)) {
    flex: 1 0 100%;
  }

  .personnel-list-table :deep(.vxe-body--column .ant-btn) {
    min-width: 44px;
    height: 44px;
    padding-inline: var(--os-s2);
    margin-inline-start: calc(-1 * var(--os-s2));
  }

  /* 标题一行，业务按钮放不下就换行。 */
  .personnel-list-table :deep(.vxe-toolbar),
  .personnel-list-table :deep(.vxe-tools--wrapper) {
    flex-wrap: wrap;
    height: auto;
  }

  .personnel-list-table :deep(.vxe-buttons--wrapper) {
    flex: 1 0 auto;
  }

  /* 工具图标是给宽表用的，手机只留业务按钮。 */
  .personnel-list-table :deep(.vxe-tools--operate),
  .personnel-list-table :deep(.vxe-pager--jump-prev),
  .personnel-list-table :deep(.vxe-pager--jump-next),
  .personnel-list-table :deep(.vxe-pager--sizes),
  .personnel-list-table :deep(.vxe-pager--jump) {
    display: none;
  }

  .personnel-list-table :deep(.vxe-pager button) {
    min-width: 44px;
    height: 44px;
  }
}

.personnel-list-body {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  min-width: 0;
  height: 100%;

  @media (width <= 760px) {
    height: auto;
  }
}

.personnel-list-body :deep(.os-page-head) {
  margin-bottom: 0;
}

.personnel-list-body :deep(.os-page-main) {
  flex: 1;
  gap: var(--os-s3);
  min-height: 0;
}

.personnel-list-tabs {
  flex: none;
  align-self: flex-start;
}

.personnel-list-table {
  flex: 1;
  min-height: 320px;
  overflow: hidden;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    min-height: 0;
    overflow: visible;
  }
}

/* 状态图形与同一行的文字对齐。 */
.personnel-list-table :deep(.os-status) {
  vertical-align: middle;
}

/* 电脑上清单占满剩余高度，表头和分页始终看得见。 */
</style>
