<script setup lang="ts">
// 身份证两面在同一份文件里时只交一份。其他证件交信息页，不显示这一条。
import type { EntryData } from './fields';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Checkbox as ACheckbox } from 'ant-design-vue';

const props = defineProps<{ data: EntryData }>(); // 当前单据的可见内容
defineEmits<{ both: [checked: boolean] }>();
const shown = computed(
  () =>
    props.data.allowed.includes('identity.photo') &&
    props.data.values['identity.kind'] === 'CN_ID',
);
</script>

<template>
  <ACheckbox
    v-if="shown"
    :checked="data.both"
    class="entry-both"
    @update:checked="(checked: boolean) => $emit('both', checked)"
  >
    {{ $t('myEntry.both') }}
  </ACheckbox>
</template>

<style scoped>
/* 整行都能点。 */
.entry-both {
  display: flex;
  align-items: center;
  min-height: 44px;
  margin-top: var(--os-s2);
}
</style>
