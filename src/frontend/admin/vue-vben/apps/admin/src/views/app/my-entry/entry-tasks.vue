<script setup lang="ts">
// 首页三项待办。缺件数量和确认页沿用同一份材料及资料清单。
import type { EntryData } from './shared/fields';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { entryFields, entryMaterials, missingEntry } from './shared/fields';
import { entryLabel } from './shared/labels';

const props = defineProps<{ canSubmit: boolean; data: EntryData }>(); // 当前可见内容和提交动作
defineEmits<{ open: [step: number] }>();
const missing = computed(() => missingEntry(props.data));
const fields = computed(() => entryFields(props.data));
const materials = computed(() => entryMaterials(props.data));
</script>

<template>
  <a-card :bordered="false">
    <template #title>
      {{ $t('myEntry.todo')
      }}<small class="text-muted-foreground ml-3 font-normal">{{
        $t('myEntry.todoHint')
      }}</small>
    </template>
    <table class="tasks">
      <thead>
        <tr>
          <th>{{ $t('myEntry.task') }}</th>
          <th>{{ $t('myEntry.requirement') }}</th>
          <th>{{ $t('myEntry.progress') }}</th>
          <th>{{ $t('myEntry.actions') }}</th>
        </tr>
      </thead>
      <tbody>
        <!-- 已有资料只读时仍可查看核对。 -->
        <tr v-if="fields.length > 0">
          <td>1 {{ $t('myEntry.fillProfile') }}</td>
          <td>
            {{
              fields
                .map((row) => entryLabel(row.key))
                .join($t('myEntry.separator'))
            }}
          </td>
          <td>
            <a-tag
              v-if="fields.some((row) => missing.includes(row.key))"
              color="orange"
            >
              {{
                $t('myEntry.left', {
                  count: fields.filter((row) => missing.includes(row.key))
                    .length,
                })
              }}
            </a-tag>
            <a-tag v-else color="green">{{ $t('myEntry.complete') }}</a-tag>
          </td>
          <td>
            <a-button type="primary" @click="$emit('open', 1)">
              {{
                entryLabel(
                  fields.some((row) => row.editable) ? 'startFill' : 'recheck',
                )
              }}
            </a-button>
          </td>
        </tr>
        <tr v-if="materials.length > 0">
          <td>2 {{ $t('myEntry.addPhotos') }}</td>
          <td>
            {{
              materials
                .filter((row) => row.required)
                .map((row) => entryLabel(row.category))
                .join($t('myEntry.separator'))
            }}
          </td>
          <td>
            <a-tag
              v-if="materials.some((row) => missing.includes(row.category))"
              color="orange"
            >
              {{
                $t('myEntry.left', {
                  count: materials.filter((row) =>
                    missing.includes(row.category),
                  ).length,
                })
              }}
            </a-tag>
            <a-tag v-else color="green">{{ $t('myEntry.complete') }}</a-tag>
          </td>
          <td>
            <a-button @click="$emit('open', 2)">
              {{
                entryLabel(
                  materials.some((row) => row.editable)
                    ? 'startUpload'
                    : 'recheck',
                )
              }}
            </a-button>
          </td>
        </tr>
        <!-- 缺件不能从待办直接提交。 -->
        <tr v-if="canSubmit">
          <td>3 {{ $t('myEntry.review') }}</td>
          <td>{{ $t('myEntry.beforeSubmit') }}</td>
          <td>
            <a-tag>
              {{ entryLabel(missing.length > 0 ? 'waiting' : 'ready') }}
            </a-tag>
          </td>
          <td>
            <a-button :disabled="missing.length > 0" @click="$emit('open', 3)">
              {{ $t('myEntry.review') }}
            </a-button>
          </td>
        </tr>
      </tbody>
    </table>
  </a-card>
</template>
