<script setup lang="ts">
// 五维条件由同一核准事项和本次已选对象给出，不展开其他对象或敏感值。
import type { TemplateItem } from '#/api/composables/enterprise-access';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { messages } from './messages';

const props = defineProps<{ ids?: string[]; item?: TemplateItem }>();
const { t } = useI18n({ messages, useScope: 'local' });
// 只显示被本次授权选中的范围。
const objects = computed(() =>
  props.item?.objects
    ?.filter((row) => row.id && props.ids?.includes(row.id))
    .map((row) =>
      [
        row.kind,
        row.name || row.id,
        row.group ? `${t('group')} ${row.group}` : '',
      ]
        .filter(Boolean)
        .join(' · '),
    )
    .join('、'),
);
const fields = computed(() =>
  props.item?.fields
    ?.map((row) => [row.name, row.uses?.join('、')].filter(Boolean).join(' · '))
    .join('，'),
);
const flow = computed(() =>
  [props.item?.node, props.item?.flow, props.item?.states?.join('、')]
    .filter(Boolean)
    .join(' · '),
);
</script>
<template>
  <dl
    v-if="item?.resource || item?.action"
    data-testid="role-dimensions"
    class="my-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 break-words text-sm"
  >
    <dt class="text-muted-foreground">{{ t('menu') }}</dt>
    <dd>{{ item?.resource || '—' }}</dd>
    <dt class="text-muted-foreground">{{ t('action') }}</dt>
    <dd>{{ item?.action || '—' }}</dd>
    <dt class="text-muted-foreground">{{ t('range') }}</dt>
    <dd>{{ objects || '—' }}</dd>
    <dt class="text-muted-foreground">{{ t('field') }}</dt>
    <dd>{{ fields || '—' }}</dd>
    <dt class="text-muted-foreground">{{ t('flow') }}</dt>
    <dd>{{ flow || '—' }}</dd>
  </dl>
</template>
