<script setup lang="ts">
// 资料和银行卡按同一份授权投影展示，可在确认页收成只读对照表。
import type { EntryData } from './fields';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { entryFields } from './fields';
import { entryLabel, entryValue } from './labels';

const props = defineProps<{
  data: EntryData; // 草稿和开放字段
  errors?: string[]; // 定位必填项
  original?: Record<string, string>; // 退回时保留原值
  summary?: boolean; // 确认页仅展示
}>();
defineEmits<{ change: [key: string, value: string] }>();
const rows = computed(() => entryFields(props.data));
// 无可见项的整个分区不渲染。
const sections = computed(() =>
  ['personal', 'bank']
    .map((group) => ({
      group,
      fields: rows.value.filter((row) => row.group === group),
    }))
    .filter((section) => section.fields.length),
);
const documents = computed(() =>
  ['CN_ID', 'PASSPORT', 'OTHER'].map((value) => ({
    value,
    label: entryLabel(value),
  })),
);
</script>

<template>
  <a-card
    v-if="summary && rows.length > 0"
    :title="$t('myEntry.personalBank')"
    :bordered="false"
  >
    <template #extra><slot name="extra"></slot></template>
    <dl class="border-border m-0 grid border-l border-t md:grid-cols-2">
      <div
        v-for="row in rows"
        :key="row.key"
        class="border-border grid grid-cols-[9rem_1fr] border-b border-r"
      >
        <dt class="bg-muted p-3">{{ entryLabel(row.key) }}</dt>
        <dd class="m-0 break-all p-3">{{ entryValue(row.key, row.value) }}</dd>
      </div>
    </dl>
  </a-card>
  <template v-else-if="!summary">
    <a-card
      v-for="{ group, fields } in sections"
      :key="group"
      :bordered="false"
    >
      <template #title>
        {{ entryLabel(group) }}
        <small
          v-if="fields.some((row) => row.editable)"
          class="text-muted-foreground ml-2 font-normal"
        >
          {{ entryLabel(group, 'Note') }}
        </small>
      </template>
      <!-- 证件和卡号均为文本，保留前导零。 -->
      <div class="grid gap-x-6 gap-y-5 md:grid-cols-2 xl:grid-cols-3">
        <div
          v-for="row in fields"
          :key="row.key"
          :data-entry="row.key"
          class="grid grid-cols-[6rem_1fr] items-start gap-2"
          :class="{ 'xl:col-start-1': row.key === 'identity.kind' }"
        >
          <label class="pt-1 text-right font-medium" :for="`entry-${row.key}`">
            {{ entryLabel(row.key) }}
          </label>
          <div class="min-w-0">
            <p
              v-if="data.reasons?.[row.key]"
              class="text-destructive whitespace-pre-wrap"
            >
              {{ $t('myEntry.returnReason') }} · {{ data.reasons[row.key] }}
            </p>
            <p v-if="original?.[row.key] && row.editable" class="break-all">
              {{ $t('myEntry.previous') }} ·
              {{ entryValue(row.key, original[row.key]) }}
            </p>
            <div v-if="!row.editable" class="break-all pt-1">
              {{ entryValue(row.key, row.value) }}
            </div>
            <a-select
              v-else-if="row.key === 'identity.kind'"
              :id="`entry-${row.key}`"
              class="w-full"
              :options="documents"
              :value="row.value || undefined"
              :status="errors?.includes(row.key) ? 'error' : undefined"
              @change="(value: string) => $emit('change', row.key, value)"
            />
            <a-input
              v-else
              :id="`entry-${row.key}`"
              autocomplete="off"
              :value="row.value"
              :status="errors?.includes(row.key) ? 'error' : undefined"
              aria-required="true"
              @update:value="(value: string) => $emit('change', row.key, value)"
            />
            <!-- 帮助文字只出现在能编辑的字段下方。 -->
            <div v-if="errors?.includes(row.key)" class="text-destructive mt-1">
              {{ $t('myEntry.missing') }}
            </div>
            <div
              v-else-if="row.editable && row.key !== 'bank.name'"
              class="text-muted-foreground mt-1 text-xs"
            >
              {{ entryLabel(row.key, 'Help') }}
            </div>
          </div>
        </div>
        <div v-if="group === 'bank' && data.values.name" class="pt-1">
          <b class="mr-2">{{ $t('myEntry.holder') }}</b>
          <span>{{ data.values.name }}</span>
          <div class="text-muted-foreground mt-2 text-xs">
            {{ $t('myEntry.sameName') }}
          </div>
        </div>
      </div>
    </a-card>
  </template>
</template>
