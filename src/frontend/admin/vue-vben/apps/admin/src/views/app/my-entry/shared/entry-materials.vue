<script setup lang="ts">
import type { PhotoSource } from '../../personnel/shared/photo-viewer';
import type { EntryData } from './fields';

// 材料清单只负责槽位、回执与交互，每份材料自己上传、自己说明失败。
import type { MaterialPart } from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsCard, OsList, OsStatus } from '#/components/os';
import { PersonnelPhoto } from '#/views/app/personnel/shared';

import { text } from '../words';
import EntryBoth from './entry-both.vue';
import EntryRow from './entry-row.vue';
import EntryUpload from './entry-upload.vue';
import { entryMaterials, materialName } from './fields';
import { entryLabel } from './labels';
import { uploadCaption, useSending } from './uploading';

const props = defineProps<{
  data: EntryData; // 资料与已交类别
  disabled?: boolean; // 正在办理其他事，暂时不能传
  errors?: string[]; // 未交齐的材料
  send?: (category: string, part: MaterialPart) => Promise<unknown>; // 绑定单据的上传
  sources?: Record<string, PhotoSource>; // 按类别提供授权原图
  summary?: boolean; // 只读确认
  version?: string; // 单据版本
}>();
defineEmits<{
  both: [checked: boolean];
  uploaded: [category: string, receipt: unknown];
}>();
const rows = computed(() => entryMaterials(props.data));
const editable = computed(() =>
  Boolean(
    !props.summary && props.send && rows.value.some((row) => row.editable),
  ),
);
const { locked, track } = useSending();

// 允许按照片或核验项提供提示，核对页不重复显示。
function hint(category: string, key: string) {
  if (props.summary) return;
  return props.data.hints?.[category] || props.data.hints?.[key];
}
</script>

<template>
  <OsCard v-if="rows.length > 0" :title="$t('myEntry.photos')">
    <template #extra><slot name="extra"></slot></template>
    <p v-if="editable" class="entry-materials-note">
      {{ $t('myEntry.format') }}
    </p>
    <!-- 只显示材料名和页序，不显示原始文件名。 -->
    <OsList :label="$t('myEntry.photos')">
      <EntryRow v-for="row in rows" :key="row.category" :name="row.category">
        {{ entryLabel(row.category) }}
        <span class="entry-materials-need">
          {{ entryLabel(row.required ? 'required' : 'optional') }}
        </span>
        <template #meta>
          <OsStatus v-if="row.present" kind="good">
            {{ text('handed') }}
          </OsStatus>
          <OsStatus
            v-else
            :kind="errors?.includes(row.category) ? 'bad' : 'note'"
          >
            {{ $t('myEntry.absent') }}
          </OsStatus>
          <span v-if="editable && row.editable && !row.present">
            {{ entryLabel(row.category, 'Note') }}
          </span>
          <!-- 有权看原件时可以打开，没有时只写名称。 -->
          <PersonnelPhoto
            v-if="sources?.[row.category]"
            v-bind="sources[row.category]!"
            :label="materialName(entryLabel(row.category), 1)"
          />
          <span v-else-if="row.present">
            {{ materialName(entryLabel(row.category), 1) }}
          </span>
          <span v-if="hint(row.category, row.key)">
            {{ hint(row.category, row.key) }}
          </span>
          <!-- 退回原因保留原来的换行。 -->
          <p v-if="data.reasons?.[row.key]" class="entry-materials-reason">
            {{ $t('myEntry.returnReason') }} · {{ data.reasons[row.key] }}
          </p>
        </template>
        <!-- 右边只放上传，失败说明也留在这一份里。 -->
        <template v-if="!summary && send && row.editable" #action>
          <EntryUpload
            :category="row.category"
            :disabled="disabled || locked(row.category)"
            :label="uploadCaption(row.present, row.required)"
            :present="row.present"
            :send="send"
            :version="version"
            @busy="track(row.category, $event)"
            @uploaded="(receipt) => $emit('uploaded', row.category, receipt)"
          />
        </template>
      </EntryRow>
    </OsList>
    <EntryBoth v-if="editable" :data="data" @both="$emit('both', $event)" />
  </OsCard>
</template>

<style scoped>
.entry-materials-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.entry-materials-need {
  margin-left: var(--os-s2);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
}

.entry-materials-reason {
  width: 100%;
  margin: 0;
  color: var(--os-bad);
  white-space: pre-wrap;
}
</style>
