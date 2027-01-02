<script setup lang="ts">
// 审计记录：按请求号查，时间在左，谁办了什么在右。
import type { WorkTrace } from '#/api/composables/enterprise-workflow';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsState, OsTimeline } from '#/components/os';

import { messages } from './messages';
import { timeText } from './presentation';

const props = defineProps<{ events?: WorkTrace[] }>(); // 没查过时不传
defineEmits<{ trace: [] }>();
const query = defineModel<string>('query', { required: true });
const { t, locale } = useI18n({ messages, useScope: 'local' });

// 事件名去掉内部前缀，版本只写从几到几。
const rows = computed(() =>
  (props.events ?? []).map((event, index) => ({
    key: event.id ?? index,
    note: [
      event.requestKey,
      event.traceId,
      `${event.previousVersion || 0} → ${event.version || 0}`,
    ]
      .filter(Boolean)
      .join(' · '),
    text: [
      t(event.action?.replace(/^WF_/u, '') || 'event'),
      t(event.outcome || 'result'),
      event.actor,
    ]
      .filter(Boolean)
      .join(' · '),
    time: timeText((key) => t(key), event.at, locale.value),
  })),
);
</script>
<template>
  <section class="work-part">
    <h4>{{ t('trace') }}</h4>
    <div class="work-query">
      <input v-model="query" :aria-label="t('key')" :placeholder="t('key')" />
      <Button data-testid="work-events" @click="$emit('trace')">
        {{ t('query') }}
      </Button>
    </div>
    <OsState v-if="events?.length === 0" kind="empty" :title="t('empty')" />
    <OsTimeline v-else-if="events" :label="t('trace')" :rows="rows" />
  </section>
</template>
<style scoped>
.work-query {
  display: flex;
  gap: var(--os-s2);
}
</style>
