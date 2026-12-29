<script setup lang="ts">
import type { PhotoSource } from '../../personnel/shared/photo-viewer';
import type { EntryData } from './fields';

// 材料清单只负责槽位、回执与交互，上传和查看复用受控组件。
import type { MaterialPart } from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Checkbox as ACheckbox } from 'ant-design-vue';

import { PersonnelPhoto, PersonnelUpload } from '#/views/app/personnel/shared';

import { entryMaterials, materialName } from './fields';
import { entryLabel } from './labels';

const props = defineProps<{
  data: EntryData; // 资料与已交类别
  errors?: string[]; // 未交齐的材料
  send?: (category: string, part: MaterialPart) => Promise<unknown>; // 绑定单据的上传
  sources?: Record<string, PhotoSource>; // 按类别提供授权原图
  summary?: boolean; // 只读确认
}>();
defineEmits<{
  both: [checked: boolean];
  uploaded: [category: string, receipt: unknown];
}>();
const rows = computed(() => entryMaterials(props.data));
const editable = computed(
  () => !props.summary && props.send && rows.value.some((row) => row.editable),
);
// 未获得识别结果不产生空列。
const recognition = computed(() =>
  rows.value.some((row) => hint(row.category, row.key)),
);

// 允许按照片或核验项提供提示。
function hint(category: string, key: string) {
  return props.data.hints?.[category] || props.data.hints?.[key];
}
</script>

<template>
  <a-card v-if="rows.length > 0" :bordered="false">
    <template #title>
      {{ $t('myEntry.photos') }}
      <small v-if="editable" class="text-muted-foreground ml-2 font-normal">{{
        $t('myEntry.format')
      }}</small>
    </template>
    <template #extra><slot name="extra"></slot></template>
    <div class="overflow-x-auto">
      <table class="w-full text-left">
        <thead class="bg-muted">
          <tr>
            <th>{{ $t('myEntry.material') }}</th>
            <th>{{ $t('myEntry.requirement') }}</th>
            <th v-if="editable">{{ $t('myEntry.how') }}</th>
            <th>{{ entryLabel(editable ? 'uploaded' : 'file') }}</th>
            <th v-if="recognition && !summary">
              {{ $t('myEntry.recognition') }}
            </th>
            <th v-if="editable || sources">{{ $t('myEntry.actions') }}</th>
          </tr>
        </thead>
        <!-- 只显示材料名和页序，不显示原始文件名。 -->
        <tbody>
          <tr
            v-for="row in rows"
            :key="row.category"
            :data-entry="row.category"
            tabindex="-1"
          >
            <td>
              {{ entryLabel(row.category) }}
              <div
                v-if="data.reasons?.[row.key]"
                class="text-destructive whitespace-pre-wrap"
              >
                {{ data.reasons[row.key] }}
              </div>
            </td>
            <td>
              <a-tag :color="row.required ? 'red' : undefined">
                {{ entryLabel(row.required ? 'required' : 'optional') }}
              </a-tag>
            </td>
            <td v-if="editable">{{ entryLabel(row.category, 'Note') }}</td>
            <td :class="{ 'text-destructive': errors?.includes(row.category) }">
              {{
                row.present
                  ? materialName(entryLabel(row.category), 1)
                  : $t('myEntry.absent')
              }}
            </td>
            <td v-if="recognition && !summary">
              {{ hint(row.category, row.key) }}
            </td>
            <td v-if="editable || sources">
              <div class="flex flex-wrap items-center gap-2">
                <PersonnelPhoto
                  v-if="sources?.[row.category]"
                  v-bind="sources[row.category]!"
                  :label="materialName(entryLabel(row.category), 1)"
                />
                <!-- 首次上传归单后重新生成该行上传表单，显示重拍或替换。 -->
                <PersonnelUpload
                  v-if="!summary && send && row.editable"
                  :key="row.present ? 'replace' : 'upload'"
                  :label="
                    row.present
                      ? entryLabel(row.required ? 'retake' : 'replace')
                      : ''
                  "
                  :send="(part) => send!(row.category, part)"
                  @uploaded="
                    (receipt) => $emit('uploaded', row.category, receipt)
                  "
                />
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <!-- 合件开关只影响身份证，其他证件交信息页。 -->
    <ACheckbox
      v-if="
        editable &&
        data.allowed.includes('identity.photo') &&
        data.values['identity.kind'] === 'CN_ID'
      "
      class="mt-4"
      :checked="data.both"
      @update:checked="(checked: boolean) => $emit('both', checked)"
    >
      {{ $t('myEntry.both') }}
    </ACheckbox>
  </a-card>
</template>

<style scoped>
th,
td {
  padding: 10px 8px;
  border-bottom: 1px solid hsl(var(--border));
}
</style>
