<script setup lang="ts">
// 经办模板选择器，仅显示后端给出的名称。
import type { Option } from './transfer';

import { computed, useId } from 'vue';

import { $t } from '@vben/locales';

import { t } from './labels';

const props = defineProps<{ disabled?: boolean; options: Option[] }>();
const choice = defineModel<Option>();
const id = useId(); // 名称和选择框对应
// 以选项序号作本地值，避免两个公司有同一家门店时混用模板。
const items = computed(() =>
  props.options.map((o, value) => ({
    value,
    label: [o.companyName, o.storeName].filter(Boolean).join(' · '),
  })),
);
</script>
<template>
  <!-- 只有一家时直接写出名称，不用再选。 -->
  <div v-if="items.length > 1" class="chooser">
    <label :for="id">{{ $t('osEntry.intake.store') }}</label>
    <a-select
      :id="id"
      class="chooser-select"
      :disabled="disabled"
      :placeholder="t('select')"
      :options="items"
      :value="choice ? options.indexOf(choice) : undefined"
      @change="choice = options[Number($event)]"
    />
  </div>
  <p v-else-if="items[0]?.label" class="chooser">
    <span>{{ $t('osEntry.intake.store') }}</span>
    <strong>{{ items[0].label }}</strong>
  </p>
</template>
<style scoped>
/* 名称在前，选择框或门店名在后 */
.chooser {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: center;
  margin: 0;
}

.chooser > label,
.chooser > span {
  color: var(--os-ink-2);
}

.chooser > strong {
  font-weight: var(--os-w-medium);
  overflow-wrap: anywhere;
}

/* 手机上占满一行 */
.chooser-select {
  flex: 1 1 240px;
  max-width: 420px;
}
</style>
