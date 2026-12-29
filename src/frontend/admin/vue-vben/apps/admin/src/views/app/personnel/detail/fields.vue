<script setup lang="ts">
// 成对展示获权资料，长编号、卡号和金额只按文字处理。
import type { DailyRow } from '../roster-daily';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { PersonnelTag } from '../shared';

const props = defineProps<{
  row: DailyRow; // 只读原始金额单位
  cells: { label: string; value: string }[]; // 获权资料
}>();
const t = (key: string) => $t('personnelDetail.' + key); // 字段标题
const units: Record<string, string> = {
  MONTH: 'month',
  MONTHLY: 'month', // 月薪
  HOUR: 'hour',
  HOURLY: 'hour', // 时薪
  DAY: 'day',
  DAILY: 'day', // 日薪
  PIECE: 'piece', // 计件
};

// 币种和计薪单位随同总金额展示。
const fee = computed(() => {
  const currency = props.row.currency;
  const unit = units[props.row.salaryUnit ?? ''];
  return [currency === 'CNY' ? t('yuan') : currency, unit ? t(unit) : undefined]
    .filter(Boolean)
    .join('/');
});
</script>

<template>
  <dl class="border-border grid grid-cols-1 border-l border-t sm:grid-cols-2">
    <div
      v-for="item in cells"
      :key="item.label"
      class="border-border grid grid-cols-[36%_1fr] border-b border-r"
    >
      <dt class="bg-muted text-muted-foreground px-3 py-2">
        {{ t(item.label) }}
      </dt>
      <dd class="m-0 break-all px-3 py-2">
        <PersonnelTag
          v-if="item.label === 'status'"
          group="status"
          :value="item.value"
        />
        <template v-else-if="item.label === 'salary'"
          >{{ item.value }} {{ fee }}</template
        >
        <template v-else>{{ item.value }}</template>
      </dd>
    </div>
    <slot></slot>
  </dl>
</template>
