<script setup lang="ts">
// 五维条件由同一核准事项和本次已选对象给出，不展开其他对象或敏感值。
import type { TemplateItem } from '#/api/composables/enterprise-access';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { messages } from './messages';

// 五维原值只供管理模板核对；普通权限抽屉仅显示业务名称和必要的工资组限制。
// 布尔属性缺省即为普通展示，未改动的调用方无需传值。
const props = defineProps<{
  advanced?: boolean;
  ids?: string[];
  item?: TemplateItem;
}>();
const { t } = useI18n({ messages, useScope: 'local' });
// 普通展示缺名称时提示待核对，不以内部号充当名称。
function objectLabel(row: NonNullable<TemplateItem['objects']>[number]) {
  return [
    props.advanced ? row.kind : '',
    row.name || (props.advanced ? row.id : t('hcm.personal.pending')),
    row.group ? `${t('group')} ${row.group}` : '',
  ]
    .filter(Boolean)
    .join(' · ');
}
// 只显示被本次授权选中的范围。
const objects = computed(() =>
  props.item?.objects
    ?.filter((row) => row.id && props.ids?.includes(row.id))
    .map((row) => objectLabel(row))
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
    v-if="advanced ? item?.resource || item?.action : objects"
    data-testid="role-dimensions"
    class="my-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 break-words text-sm"
  >
    <template v-if="advanced">
      <dt class="text-muted-foreground">{{ t('menu') }}</dt>
      <dd>{{ item?.resource || '—' }}</dd>
      <dt class="text-muted-foreground">{{ t('action') }}</dt>
      <dd>{{ item?.action || '—' }}</dd>
    </template>
    <dt class="text-muted-foreground">{{ t('range') }}</dt>
    <dd>{{ objects || '—' }}</dd>
    <template v-if="advanced">
      <dt class="text-muted-foreground">{{ t('field') }}</dt>
      <dd>{{ fields || '—' }}</dd>
      <dt class="text-muted-foreground">{{ t('flow') }}</dt>
      <dd>{{ flow || '—' }}</dd>
    </template>
  </dl>
</template>
