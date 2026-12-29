<script setup lang="ts">
// 经办模板选择器，仅显示后端给出的名称。
import type { Option } from './transfer';

import { computed } from 'vue';

import { t } from './labels';

const props = defineProps<{ disabled?: boolean; options: Option[] }>();
const choice = defineModel<Option>();
// 以选项序号作本地值，避免两个公司有同一家门店时混用模板。
const items = computed(() =>
  props.options.map((o, value) => ({
    value,
    label: [o.companyName, o.storeName].filter(Boolean).join(' · '),
  })),
);
</script>
<template>
  <a-select
    v-if="items.length > 1"
    class="mb-4 min-w-60"
    :disabled="disabled"
    :placeholder="t('select')"
    :options="items"
    :value="choice ? options.indexOf(choice) : undefined"
    @change="choice = options[Number($event)]"
  />
  <p v-else-if="items[0]?.label">{{ items[0].label }}</p>
</template>
