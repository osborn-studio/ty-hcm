<script setup lang="ts">
import type { PhotoSource } from '../personnel/shared/photo-viewer';
import type { EntryData } from './shared/fields';

// 补交页按退回与通过分区，未受影响的项目不重新填写。
import type { MaterialPart } from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { approvedRows } from './display';
import EntryApproved from './entry-approved.vue';
import { EntryMaterials, EntryProfile, materialKey } from './shared';

const props = defineProps<{
  data: EntryData; // 草稿
  errors: string[]; // 待补齐的项目
  original?: Record<string, string>; // 退回时的内容
  send: (category: string, part: MaterialPart) => Promise<unknown>; // 传输材料
  sources?: Record<string, PhotoSource>; // 当前可查看的照片
}>();
defineEmits<{ both: [value: boolean]; change: [key: string, value: string] }>();
// 补交控件只展示退回项及只读重认项，不重复展示通过项。
const returned = computed(() => {
  const { data } = props;
  const keys = new Set([...data.allowed, ...Object.keys(data.reasons ?? {})]);
  const values = Object.fromEntries(
    Object.entries(data.values).filter(([key]) => keys.has(key)),
  );
  return { ...data, values };
});
// 只读重认也需要保留对应材料，避免把原件入口放在已通过区。
const photos = computed(() => {
  const { data } = props;
  const visible = new Set([
    ...data.allowed,
    ...Object.keys(data.reasons ?? {}),
  ]);
  const values = {
    ...returned.value.values,
    'identity.kind': data.values['identity.kind'] ?? '',
  };
  const uploaded = data.uploaded?.filter((category) =>
    visible.has(materialKey(category)),
  );
  return { ...returned.value, values, uploaded };
});
</script>

<template>
  <div class="paper">
    <b>{{
      $t('myEntry.correctItems', {
        count: Object.keys(data.reasons ?? {}).length,
      })
    }}</b>
    {{ $t('myEntry.supplyIntro') }}
  </div>
  <EntryProfile
    :data="returned"
    :original="original"
    :errors="errors"
    @change="(key, value) => $emit('change', key, value)"
  />
  <!-- 证件类型决定材料要求，补交页不开放未退回的原照。 -->
  <EntryMaterials
    :data="photos"
    :sources="sources"
    :send="send"
    :errors="errors"
    @both="$emit('both', $event)"
  />
  <EntryApproved :rows="approvedRows(data)" />
</template>
