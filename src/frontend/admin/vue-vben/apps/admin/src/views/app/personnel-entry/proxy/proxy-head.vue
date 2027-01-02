<script setup lang="ts">
// 页头先说替谁填、为什么代录，下面是这张单的用工安排。
import type { Detail } from '../issue';
import type { EntryRow } from '../list';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { PersonnelTag } from '#/views/app/personnel/shared';

import OsStatus from '../../../../components/os/os-status.vue';
import { label } from '../presentation';

const props = defineProps<{
  detail?: Detail; // 获权正文
  meeting: boolean; // 当面核对
  row: EntryRow; // 原单
}>();
defineEmits<{ back: [] }>();

// 没有权限看姓名时只说「员工」，不留空。
const heading = computed(() => {
  const name = props.row.employeeName || props.detail?.values?.name;
  const key = props.meeting ? 'meet' : 'for';
  return name
    ? $t(`osEntry.proxy.${key}`, { name })
    : $t(`osEntry.proxy.${key}Someone`);
});

// 原因只认已知的三种，补充说明跟在后面。
const reason = computed(() => {
  const { proxyDetail, proxyReason = '' } = props.detail ?? {};
  const known = ['NO_COMPUTER', 'NO_LOGIN', 'OTHER'].includes(proxyReason);
  const parts = [known ? label(proxyReason) : '', proxyDetail];
  return parts.filter(Boolean).join(' · ');
});

// 本人说有误要先处理，已认可的用对勾，其余只作说明。
const kind = computed(() => {
  const value = props.detail?.confirmation;
  if (value === '本人说有误') return 'bad';
  return value === '本人未确认' ? 'note' : 'good';
});
</script>

<template>
  <section class="proxy-head">
    <a-button class="proxy-head-back" type="link" @click="$emit('back')">
      ‹ {{ label('back') }}
    </a-button>
    <!-- 替谁填是这一页最大的字 -->
    <h2>{{ heading }}</h2>
    <p v-if="reason">{{ $t('osEntry.proxy.why', { reason }) }}</p>
    <!-- 办理进度和本人有没有确认，两件事分开写 -->
    <div class="proxy-head-state">
      <PersonnelTag :value="detail?.progress || row.progress" />
      <OsStatus v-if="detail?.confirmation" :kind="kind">
        {{ detail.confirmation }}
      </OsStatus>
    </div>
  </section>
</template>

<style scoped>
.proxy-head-back {
  padding-inline: 0;

  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}

/* 姓名再长也在面板里换行 */
.proxy-head h2 {
  margin: 0;
  font-size: var(--os-t-xl);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
  overflow-wrap: anywhere;
}

.proxy-head p {
  margin: var(--os-s1) 0 0;
  line-height: var(--os-lh);
  color: var(--os-ink-2);
  overflow-wrap: anywhere;
}

/* 状态放不下时换行 */
.proxy-head-state {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s4);
  margin-top: var(--os-s2);
}
</style>
