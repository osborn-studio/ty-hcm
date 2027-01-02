<script setup lang="ts">
// 已交的照片不能自己换时，写明要重拍找谁。能自己重拍的有按钮，不出现这一句。
import type { EntryData } from './shared/fields';

import { computed } from 'vue';

import { OsNotice } from '#/components/os';

import { entryMaterials } from './shared/fields';
import { text } from './words';

const props = defineProps<{
  data: EntryData; // 当前单据的可见内容
}>();
// 只看必交的证件和银行卡照片，选交材料不提重拍。
const fixed = computed(() =>
  entryMaterials(props.data).some(
    (row) => row.required && row.present && !row.editable,
  ),
);
</script>

<template>
  <OsNotice v-if="fixed">{{ text('photoFixed') }}</OsNotice>
</template>
