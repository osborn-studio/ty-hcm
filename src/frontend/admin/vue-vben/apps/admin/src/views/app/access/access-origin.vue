<script setup lang="ts">
// 原始授权及模拟命中来源仅展示当前核准目录中的可见标签。
import type {
  AccessOrigin,
  AccessPanel,
} from '#/api/composables/enterprise-access';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { timeText } from './display';
import GrantFacts from './grant-facts.vue';
import { messages } from './messages';

const props = defineProps<{
  /** 已经按来源分组时，来源写在组名上，这里不再重复。 */
  grouped?: boolean;
  origin: AccessOrigin;
  panel: AccessPanel;
}>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const item = computed(() =>
  props.panel.catalog?.items?.find((row) => row.id === props.origin.itemId),
);
const object = computed(() =>
  item.value?.objects?.find((row) => row.id === props.origin.objectId),
);
// 角色写角色名，个人授权没有名字，只写类型。
const source = computed(() => {
  const type = t(props.origin.source || 'unknown');
  if (props.origin.source !== 'ROLE') return type;
  const name = props.origin.label || t('unavailableName');
  return [name, type];
});
// 换算不出时间时不写标签，由资料栏写「没有记录」。
const until = computed(() => {
  const time = timeText(
    props.origin.until,
    locale?.value,
    props.panel.timeZone,
  );
  return time && `${t('currentUntil')} · ${time}`;
});
</script>
<template>
  <GrantFacts
    :can="item?.name || t('unavailableName')"
    :source="grouped ? undefined : source"
    :until="until"
    :who="object?.name || t('unavailableName')"
  />
</template>
