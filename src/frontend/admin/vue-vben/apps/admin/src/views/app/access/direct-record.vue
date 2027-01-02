<script setup lang="ts">
// 一条个人授权：写清能做什么、能看谁、到什么时候，以及来源和理由。能撤销的带撤销按钮。
import type { DirectRecord } from '#/api/composables/enterprise-access';

import { computed } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsStatus } from '#/components/os';

import { zoneLabel } from '../presentation';
import { revocable } from './direct';
import { dayRange, timeText } from './display';
import GrantFacts from './grant-facts.vue';
import { messages } from './messages';

const props = defineProps<{
  /** 现在不能点撤销，例如正在提交。 */
  disabled?: boolean;
  entry: DirectRecord;
  /** 账套时区。 */
  timeZone?: string;
  /** 现在能不能开始撤销，由办理表单决定。 */
  writable?: boolean;
}>();
const emit = defineEmits<{ revoke: [] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const language = computed(() => locale?.value ?? 'zh-CN');

/** 按账套时区写时间。 */
function time(value?: string) {
  return timeText(value, language.value, props.timeZone);
}

/** 有时间才带上说明，没有时间由资料栏写「没有记录」。 */
function named(label: string, value?: string) {
  const text = time(value);
  return text && `${t(label)} · ${text}`;
}

// 拒绝写在事项前面，不能被看成允许。
const allowed = computed(() =>
  props.entry.effect === 'DENY'
    ? `${t('DENY')} · ${props.entry.itemName}`
    : props.entry.itemName,
);

// 业务日期按账套日历算，后面写明时区。
const days = computed(() => {
  const { dateFrom, dateTo } = props.entry;
  const range = dayRange(dateFrom, dateTo, $t('os.none'));
  return (
    range && `${range} · ${zoneLabel(props.timeZone ?? '', language.value)}`
  );
});

// 撤销时间和撤销理由分两行写，还没到时间的写明是预约。
const revoked = computed(() => {
  const { revokedAt, revokeReason, status } = props.entry;
  if (!revokedAt) return;
  const label = status === 'REVOKED' ? 'REVOKED' : 'scheduled';
  return [named(label, revokedAt), revokeReason ?? ''];
});

// 撤销按钮的名字带上事项和范围，读屏能分清是哪一条。
const name = computed(() =>
  [props.entry.itemName, props.entry.objectName].filter(Boolean).join(' · '),
);
</script>
<template>
  <li class="direct-record" data-testid="direct-record">
    <div class="direct-record-head">
      <!-- 已生效用对勾，其余都是说明。到期和撤销是正常结束，不标红。 -->
      <OsStatus :kind="entry.status === 'ACTIVE' ? 'good' : 'note'">
        {{ t(entry.status || 'unknown') }}
      </OsStatus>
      <span>{{ t(entry.effect || 'unknown') }}</span>
      <Button
        v-if="writable && revocable(entry)"
        :aria-label="$t('osAccess.access.revokeOne', { name })"
        :disabled="disabled"
        class="ml-auto"
        data-testid="direct-revoke"
        size="small"
        @click="emit('revoke')"
      >
        {{ t('REVOKE') }}
      </Button>
    </div>
    <GrantFacts
      :can="allowed"
      :days="days"
      :from="time(entry.from)"
      :reason="entry.reason ?? ''"
      :revoked="revoked"
      :source="t('DIRECT')"
      :until="named('originalUntil', entry.until)"
      :who="entry.objectName"
    />
  </li>
</template>
<style scoped>
.direct-record {
  padding: var(--os-s3) 0;
  border-bottom: var(--os-bw) solid var(--os-line);
}

.direct-record:last-child {
  border-bottom: 0;
}

/* 状态和撤销按钮在同一行，按钮靠右。 */
.direct-record-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
  min-height: var(--os-ctl-s);
  font-size: var(--os-t-sm);
}
</style>
