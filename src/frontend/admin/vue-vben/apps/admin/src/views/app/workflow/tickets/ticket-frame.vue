<script setup lang="ts" generic="T extends object">
// 审批、异动、离职清单共用的一页：页头、分段、筛选，电脑画表格，手机画两三行一条。
import { computed } from 'vue';

import { OsList, OsPage, OsSegment, OsState } from '#/components/os';

import { usePhone } from './phone';
import TicketPager from './ticket-pager.vue';
import TicketState from './ticket-state.vue';

const props = defineProps<{
  active?: string; // 当前分段
  busy?: boolean; // 正在读取
  description?: string; // 标题下一句说明
  empty: string; // 确实没有时的说法
  label: string; // 清单名称，读屏用
  message?: string; // 已转译的失败原因
  pages: { current: number; size: number; total: number }; // 手机翻页
  rows: readonly T[]; // 手机清单的行，与表格同一批
  tabs?: readonly { count?: string; key: string; label: string }[]; // 本页分段
  title: string; // 现在的情况
}>();
defineEmits<{
  retry: [];
  turn: [page: number];
  'update:active': [key: string];
}>();

const phone = usePhone();
// 服务端计数是文字，没给数量时不补 0。
const options = computed(() =>
  (props.tabs ?? []).map(({ count, key, label }) => ({
    count: count === undefined ? undefined : Number(count),
    label,
    value: key,
  })),
);
</script>
<template>
  <OsPage :description="description" :title="title">
    <template v-if="$slots.actions" #actions>
      <slot name="actions"></slot>
    </template>
    <OsSegment
      v-if="options.length > 0"
      class="ticket-tabs"
      :label="label"
      :model-value="active ?? ''"
      :options="options"
      @update:model-value="$emit('update:active', $event)"
    />
    <slot name="query"></slot>
    <!-- 手机上表格只在后台负责取数。 -->
    <section v-show="!phone" class="ticket-sheet"><slot></slot></section>
    <div v-if="phone" class="ticket-list" :aria-busy="busy">
      <OsState v-if="busy" kind="loading" />
      <OsList v-else-if="rows.length > 0" :label="label">
        <slot v-for="row in rows" name="row" :row="row"></slot>
      </OsList>
      <TicketState
        v-else
        :empty="empty"
        :message="message"
        @retry="$emit('retry')"
      />
      <TicketPager v-if="!busy" v-bind="pages" @turn="$emit('turn', $event)" />
    </div>
    <slot name="overlays"></slot>
  </OsPage>
</template>
<style scoped>
.ticket-tabs {
  align-self: flex-start;
}

/* 表格和清单都放在一张白底上。 */
.ticket-sheet {
  min-width: 0;
  overflow: hidden;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

.ticket-list {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  padding: var(--os-s1) var(--os-s4) var(--os-s3);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

/* 长的进度名在格子里换行，不压到旁边一列。 */
.ticket-sheet :deep(.ant-tag) {
  max-width: 100%;
  white-space: normal;
}

/* 空白和失败提示的文字不居中，长句好读。 */
.ticket-sheet :deep(.vxe-table--empty-content) {
  width: 100%;
  padding: var(--os-s4);
}
</style>
