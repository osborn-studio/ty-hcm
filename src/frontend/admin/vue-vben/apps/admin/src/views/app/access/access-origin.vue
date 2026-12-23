<script setup lang="ts">
// 原始授权及模拟命中来源仅展示当前核准目录中的可见标签。
import type {
  AccessOrigin,
  AccessPanel,
} from '#/api/composables/enterprise-access';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Tag } from 'ant-design-vue';

import { timeLabel } from './direct';
import { messages } from './messages';

const props = defineProps<{ origin: AccessOrigin; panel: AccessPanel }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const item = computed(() =>
  props.panel.catalog?.items?.find((row) => row.id === props.origin.itemId),
);
const object = computed(() =>
  item.value?.objects?.find((row) => row.id === props.origin.objectId),
);
</script>
<template>
  <div class="break-words py-1 text-sm">
    <Tag>{{ t(origin.source || 'unknown') }}</Tag>
    {{ origin.label }} · {{ item?.name || t('unavailableName') }} ·
    {{ object?.name || t('unavailableName') }}
    <p class="text-muted-foreground">
      {{ t('currentUntil') }} ·
      {{ timeLabel(origin.until, locale, panel.timeZone) }}
    </p>
  </div>
</template>
