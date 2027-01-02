<script setup lang="ts">
// 一份待核申请的完整内容，清单、核准确认和放弃确认共用。缺名时只写明无法显示，不显示编号。
import type { HoldLine, HoldView } from './hold-view';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { OsFacts } from '#/components/os';

import { timeLabel } from './direct';
import { messages } from './hold-messages';

const props = defineProps<{ row: HoldView }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });

// 时刻一律按账套时区显示。
function time(value?: string) {
  return timeLabel(value, locale?.value, props.row.zone ?? '');
}

// 事项后列出全部对象，缺名的逐个写明无法显示。
function lineText(line: HoldLine) {
  const names = line.objects.map((name) => name || t('unnamed'));
  const objects = names.length > 0 ? names.join(t('comma')) : t('noObjects');
  return (line.item || t('unnamed')) + t('colon') + objects;
}

// 没有预约或预约时刻已过，都从核准时起生效。
const start = computed(() => {
  const { from } = props.row;
  if (!from) return t('immediately');
  return Date.parse(from) > Date.now() ? time(from) : t('passed');
});

// 生效、截止和申请信息，按核对顺序排列。
const facts = computed(() => [
  { key: 'from', label: t('from'), value: start.value },
  { key: 'until', label: t('until'), value: time(props.row.until) },
  { key: 'reason', label: t('reason'), value: props.row.reason },
  {
    key: 'applied',
    label: t('applied'),
    value: props.row.initiator || t('unnamed'),
  },
  { key: 'at', label: t('at'), value: time(props.row.createdAt) },
]);
</script>
<template>
  <div class="hold-scope">
    <!-- 先看清给谁、给的是哪一类。 -->
    <header>
      <strong>{{ row.user || t('unnamed') }}</strong>
      <span>{{ t(row.scoped ? 'scoped' : 'direct') }}</span>
    </header>
    <p v-if="row.scoped" class="hold-role">
      {{ t('role') }}{{ t('colon') }}{{ row.role || t('unnamed') }}
    </p>
    <!-- 每个事项单独列出对象和业务日期，靠左排，长名单也好读。 -->
    <section>
      <h4>{{ t('range') }}</h4>
      <p v-if="row.lines.length === 0">{{ t('roleOnly') }}</p>
      <ul v-else>
        <li v-for="(line, n) in row.lines" :key="n">
          {{ lineText(line) }}
          <small v-if="line.dateFrom || line.dateTo">
            {{ t('dates') }} {{ line.dateFrom || '—' }} {{ t('to') }}
            {{ line.dateTo || '—' }}
          </small>
        </li>
      </ul>
    </section>
    <OsFacts :rows="facts" />
  </div>
</template>
<style scoped>
.hold-scope {
  display: grid;
  gap: var(--os-s2);
  min-width: 0;
  overflow-wrap: anywhere;
}

/* 名字最醒目，类别用小一号的字跟在后面。 */
.hold-scope header {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s2);
  align-items: baseline;
}

.hold-scope strong {
  font-size: var(--os-t-md);
  font-weight: var(--os-w-bold);
}

.hold-scope header span,
.hold-scope small {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.hold-scope p,
.hold-scope ul {
  padding: 0;
  margin: 0;
  list-style: none;
}

.hold-scope h4 {
  margin: 0 0 var(--os-s1);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
}

/* 每个事项一行，日期写在下面。 */
.hold-scope li {
  padding: var(--os-s1) 0;
}

.hold-scope li + li {
  border-top: var(--os-bw) dashed var(--os-line);
}

.hold-scope small {
  display: block;
}
</style>
