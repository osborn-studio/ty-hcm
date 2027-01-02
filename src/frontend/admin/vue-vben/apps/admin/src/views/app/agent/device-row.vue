<script setup lang="ts">
// 登录过的一台电脑。本人的页面和用户管理共用。
import type { hcmservicev1_AgentTokenItem as TokenItem } from '#/api/generated/hcm/admin/service/v1';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Button as AButton } from 'ant-design-vue';

import { OsRow, OsStatus } from '#/components/os';

// 对方自报的内容先处理成纯文字。
import {
  channelText,
  deviceText,
  scopesText,
  statusView,
  timeText,
} from './presentation';

const props = defineProps<{ item: TokenItem }>();
defineEmits<{ revoke: [] }>();
const status = computed(() => statusView(props.item.status));

// 没有的内容写明是没有，不留空白。
const facts = computed(() => {
  const { book, channel, createdAt, expiresAt, lastUsedAt, scopes } =
    props.item;
  return [
    { label: $t('agent.device.scopes'), value: scopesText(scopes) },
    {
      label: $t('agent.device.book'),
      value: book || $t('agent.device.noBook'),
    },
    // 三个时间。
    { label: $t('agent.device.expiresAt'), value: timeText(expiresAt) },
    {
      label: $t('agent.device.lastUsedAt'),
      value: timeText(lastUsedAt) || $t('agent.device.neverUsed'),
    },
    { label: $t('agent.device.createdAt'), value: timeText(createdAt) },
    { label: $t('agent.device.channel'), value: channelText(channel) },
  ];
});
</script>

<template>
  <OsRow data-device class="device">
    <!-- 名字由那台电脑填写，只当纯文字。 -->
    <bdi>{{ deviceText(item.deviceName) }}</bdi>
    <span class="device-note">{{ $t('agent.device.selfNamed') }}</span>
    <template #meta>
      <OsStatus :kind="status.kind">{{ status.text }}</OsStatus>
      <!-- 名称和内容各自不断开，放不下时整项换行。 -->
      <span v-for="fact in facts" :key="fact.label" class="device-fact">
        <span>{{ fact.label }}</span>
        <bdi>{{ fact.value }}</bdi>
      </span>
      <!-- 自动失效的要说明为什么。 -->
      <p v-if="status.hint" class="device-hint">{{ status.hint }}</p>
    </template>
    <!-- 已经不能用的没有这个按钮。 -->
    <template v-if="status.active" #action>
      <AButton @click="$emit('revoke')">
        {{ $t('agent.revoke.button') }}
      </AButton>
    </template>
  </OsRow>
</template>
<style scoped>
/* 一行有好几项，按钮跟着第一行走，不居中。 */
.device {
  align-items: flex-start;
  padding: var(--os-s3) 0;
}

.device-note {
  display: inline-block;
  margin-inline-start: var(--os-s1);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
  white-space: nowrap;
}

/* 名称淡一些，内容用正文颜色，一眼分得开。 */
.device-fact {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 0 var(--os-s1);
  overflow-wrap: anywhere;
}

.device-fact bdi {
  color: var(--os-ink);
}

/* 说明单独占一行。 */
.device-hint {
  flex-basis: 100%;
  margin: 0;
}
</style>
