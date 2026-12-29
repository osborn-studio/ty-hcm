<script setup lang="ts">
import type { EntryData } from './shared/fields';

// 上传表格下方的拖放入口，选中后只展示材料名称。
import type { MaterialPart } from '#/api';

import { computed, onScopeDispose, ref } from 'vue';

import { $t } from '@vben/locales';

import { onPersonnelClear } from '#/api';

import { useEntryDrop } from './drop';
import { entryLabel, entryMaterials } from './shared';

const props = defineProps<{
  data: EntryData; // 当前单据的可交项
  send: (category: string, part: MaterialPart) => Promise<unknown>; // 当前上传
}>();
const kind = ref<string>(); // 所选类别
const options = computed(() =>
  entryMaterials(props.data)
    .filter((row) => row.editable)
    .map((row) => ({ value: row.category, label: entryLabel(row.category) })),
);
const { selected, select, upload, busy, percent, clear, failure } =
  useEntryDrop(props.send, () => options.value.map((row) => row.value));
onScopeDispose(clear);
onPersonnelClear(clear);

// 拖放时先让本人确定材料类别，禁止浏览器直接打开文件。
function drop(event: DragEvent) {
  if (busy.value) return;
  kind.value = undefined;
  select(event.dataTransfer?.files.item(0) ?? undefined);
}
</script>

<template>
  <section v-if="options.length > 0" class="bg-card rounded-md p-5">
    <div
      class="bg-muted/40 border-border rounded-md border border-dashed p-6 text-center"
      @dragover.prevent
      @drop.prevent="drop"
    >
      <p v-if="!selected">{{ $t('myEntry.drop') }}</p>
      <a-space v-else>
        <a-select
          v-model:value="kind"
          :placeholder="$t('myEntry.choose')"
          :options="options"
          class="min-w-48"
          :disabled="busy"
        />
        <span v-if="busy">{{ $t('myEntry.uploading', { percent }) }}</span>
        <a-button
          v-else
          type="primary"
          :disabled="!kind"
          @click="kind && upload(kind)"
        >
          {{ $t('personnel.upload') }}
        </a-button>
        <a-button @click="clear">{{ $t('myEntry.cancelUpload') }}</a-button>
      </a-space>
      <div v-if="failure" class="text-destructive" role="alert">
        {{ failure }}
      </div>
      <div class="text-muted-foreground mt-2">{{ $t('myEntry.private') }}</div>
    </div>
  </section>
</template>
