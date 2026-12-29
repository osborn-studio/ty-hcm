<script setup lang="ts">
import type { PhotoSource } from '../personnel/shared/photo-viewer';
// 复用确认页、提交后详情和本人核对代录的只读表格。
import type { EntryData } from './shared/fields';

import { $t } from '@vben/locales';

import { EntryMaterials, EntryProfile } from './shared';

defineProps<{
  data: EntryData; // 可见的本人资料和材料
  editPhotos?: boolean; // 返回材料清单
  editProfile?: boolean; // 返回本人资料
  sources?: Record<string, PhotoSource>; // 查看原件的凭据由父页按次提供
}>();
defineEmits<{ edit: [step: number] }>();
</script>

<template>
  <EntryProfile :data="data" summary>
    <template v-if="editProfile" #extra>
      <a-button type="link" @click="$emit('edit', 1)">
        {{ $t('myEntry.edit') }}
      </a-button>
    </template>
  </EntryProfile>
  <EntryMaterials :data="data" :sources="sources" summary>
    <template v-if="editPhotos" #extra>
      <a-button type="link" @click="$emit('edit', 2)">
        {{ $t('myEntry.edit') }}
      </a-button>
    </template>
  </EntryMaterials>
</template>
