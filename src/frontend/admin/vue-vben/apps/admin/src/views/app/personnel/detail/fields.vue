<script setup lang="ts">
// 成对展示获权资料，长编号、卡号和金额只按文字处理。
import type { DailyRow } from '../roster-daily';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import RosterBadge from '../roster-badge.vue';
import { statusMark } from '../roster-mark';
import { payUnit } from './pay-unit';

const props = defineProps<{
  cells: { label: string; value: string }[]; // 获权资料
  row: DailyRow; // 只读原始金额单位
  wide?: boolean; // 左边宽的那一栏，几项并排
}>();
const t = (key: string) => $t(`personnelDetail.${key}`); // 字段标题

// 证件类型使用业务名称，未知类型不显示接口代码。
function identityKind(value: string) {
  if (['CN_ID', 'ID', 'ID_CARD', '居民身份证', '身份证'].includes(value))
    return t('idCard');
  if (['PASSPORT', '护照'].includes(value)) return t('passport');
  return t('otherDocument');
}

// 币种和计薪单位随同总金额展示。
const fee = computed(() => payUnit(props.row.currency, props.row.salaryUnit));
</script>

<template>
  <dl class="detail-facts" :class="{ 'detail-facts-wide': wide }">
    <div v-for="item in cells" :key="item.label">
      <dt>{{ t(item.label) }}</dt>
      <dd>
        <RosterBadge
          v-if="item.label === 'status'"
          :mark="statusMark(item.value)"
        />
        <template v-else-if="item.label === 'salary'">
          {{ item.value }} {{ fee }}
        </template>
        <template v-else-if="item.label === 'identityType'">
          {{ identityKind(item.value) }}
        </template>
        <template v-else>{{ item.value }}</template>
      </dd>
    </div>
    <slot></slot>
  </dl>
</template>
