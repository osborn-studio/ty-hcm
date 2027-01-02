<script setup lang="ts">
// 一份申请的完整内容，清单和核对共用。只显示姓名、工号、门店和岗位，不显示编号。
import type { PersonLink } from '#/api/composables/person-links';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { OsFacts, OsNotice, OsStatus } from '#/components/os';

import { timeLabel } from '../access/direct';
import { accountText, placeText } from './form';
import { messages } from './messages';

const props = defineProps<{ row: PersonLink }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const open = computed(() => props.row.state === 'OPEN');
const rebind = computed(() => props.row.action === 'REBIND');

// 姓名、工号、门店和岗位连成一行。
const employee = computed(() => {
  const who = props.row.employee;
  if (!who) return t('hidden');
  const no = who.staffNo && t('staffNo', { no: who.staffNo });
  return [who.name || t('noName'), no, placeText(who)]
    .filter(Boolean)
    .join(' · ');
});

// 待核的写会收回多少，已通过的写当时收回了多少。退回和撤回没有改动，不列。
const impact = computed(() => {
  if (!open.value && props.row.state !== 'APPROVED') return [];
  const count = {
    delegations: props.row.delegations ?? '0',
    grants: props.row.assignments ?? '0',
  };
  const label = t(open.value ? 'impact' : 'impactDone');
  const value = t(open.value ? 'revoke' : 'revoked', count);
  return [{ key: 'impact', label, value }];
});

// 时间一律按本机时区显示。
function time(value?: string) {
  return timeLabel(value, locale?.value);
}

// 处理结果，待核的没有。
const result = computed(() => {
  const { reviewedAt, reviewer, reviewReason, state } = props.row;
  if (open.value) return [];
  const rows = [
    { key: 'reviewer', label: t('reviewer'), value: reviewer || t('unnamed') },
    { key: 'reviewedAt', label: t('reviewedAt'), value: time(reviewedAt) },
  ];
  if (state !== 'RETURNED') return rows;
  return [
    ...rows,
    { key: 'back', label: t('reviewReason'), value: reviewReason },
  ];
});

// 按核对顺序排：对上谁、原来是谁、影响、谁提交的。
const facts = computed(() => {
  const { previousName, reason, source, submittedAt, submitter } = props.row;
  const previous = {
    key: 'previous',
    label: t('previous'),
    value: previousName || t('previousHidden'),
  };
  // 首次对应没有原来的人，不列这一行。
  return [
    { key: 'employee', label: t('employee'), value: employee.value },
    ...(rebind.value ? [previous] : []),
    {
      key: 'source',
      label: t('source'),
      value: t(source === 'LIST' ? 'list' : 'roster'),
    },
    ...impact.value,
    { key: 'who', label: t('submitter'), value: submitter || t('unnamed') },
    { key: 'at', label: t('submittedAt'), value: time(submittedAt) },
    { key: 'why', label: t('reasonLabel'), value: reason },
    ...result.value,
  ];
});
</script>
<template>
  <div class="link-facts">
    <!-- 先看清是哪个账号，是首次还是换人。 -->
    <header>
      <strong>
        {{ accountText(row.realname, row.username) || t('unnamed') }}
      </strong>
      <span>{{ t(rebind ? 'rebind' : 'bind') }}</span>
      <!-- 已处理的写明结果。 -->
      <OsStatus
        v-if="!open && row.state"
        :kind="row.state === 'APPROVED' ? 'good' : 'note'"
      >
        {{ t(`state.${row.state}`) }}
      </OsStatus>
    </header>
    <OsFacts :rows="facts" />
    <!-- 名字不同可能是选错了人，单独提醒。 -->
    <OsNotice v-if="open && row.nameDiffers" kind="warn">
      {{ t('differs') }}
    </OsNotice>
  </div>
</template>
<style scoped>
.link-facts {
  display: grid;
  gap: var(--os-s2);
  min-width: 0;
  overflow-wrap: anywhere;
}

/* 账号最醒目，类别用小一号的字跟在后面。 */
.link-facts header {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s2);
  align-items: baseline;
}

.link-facts strong {
  font-size: var(--os-t-md);
  font-weight: var(--os-w-bold);
}

.link-facts header span {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
