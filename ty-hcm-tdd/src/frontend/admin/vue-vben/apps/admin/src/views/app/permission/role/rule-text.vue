<script setup lang="ts">
// 回看历史时旧目录可能已经下线。缺少可见名称时原始依据仅留在高级信息。
import type {
  RoleTemplate,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import Dimensions from '../../access/dimensions.vue';
import { timeLabel } from '../../access/direct';
import { messages } from './definition-messages';
import { findItem } from './template';

const props = defineProps<{ rule: TemplateRule; target: RoleTemplate }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const item = computed(() => findItem(props.target, props.rule));
const names = computed(() =>
  props.rule.objectIds
    ?.map(
      (id) =>
        item.value?.objects?.find((row) => row.id === id)?.name ||
        t('baseUnresolved'),
    )
    .join('、'),
);
</script>
<template>
  <div class="break-words py-1">
    <p>
      {{ item?.name || t('baseUnresolved') }} ·
      {{ names || '—' }}
    </p>
    <p class="text-muted-foreground text-xs">
      {{ t('until') }}
      {{ timeLabel(rule.until, locale) }}
    </p>
    <details class="text-muted-foreground text-xs">
      <summary>{{ t('advanced') }}</summary>
      {{ t('book', { id: rule.bookId }) }} ·
      {{ t('version', { n: rule.sourceVersion }) }} · {{ rule.itemId }}
    </details>
    <!-- 角色模板回显保留五维原值，供管理核对。 -->
    <Dimensions advanced :item="item" :ids="rule.objectIds" />
  </div>
</template>
