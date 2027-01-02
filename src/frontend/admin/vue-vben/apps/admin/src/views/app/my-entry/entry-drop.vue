<script setup lang="ts">
import type { EntryData } from './shared/fields';

// 电脑上可以把文件拖进来，选中后只展示材料名称。手机上没有拖放，不显示。
import type { MaterialPart } from '#/api';

import { computed, onScopeDispose, ref, watch } from 'vue';

import { $t } from '@vben/locales';

import { onPersonnelClear } from '#/api';

import { useEntryDrop } from './drop';
import { entryLabel, entryMaterials } from './shared';
import { text } from './words';

const props = defineProps<{
  data: EntryData; // 当前单据的可交项
  disabled?: boolean; // 正在办理其他事
  send: (category: string, part: MaterialPart) => Promise<unknown>; // 当前上传
  version?: string; // 单据版本，换了以后要从头传
}>();
const kind = ref<string>(); // 所选类别
const options = computed(() =>
  entryMaterials(props.data)
    .filter((row) => row.editable)
    .map((row) => ({ value: row.category, label: entryLabel(row.category) })),
);
const { selected, select, upload, busy, percent, clear, renew, failure } =
  useEntryDrop(
    (...part) => props.send(...part),
    () => options.value.map((row) => row.value),
  );
watch(() => props.version, renew);
onScopeDispose(clear);
onPersonnelClear(clear);

// 拖放时先让本人确定材料类别，禁止浏览器直接打开文件。
function drop(event: DragEvent) {
  if (busy.value || props.disabled) return;
  kind.value = undefined;
  select(event.dataTransfer?.files.item(0) ?? undefined);
}
</script>

<template>
  <section
    v-if="options.length > 0"
    class="entry-drop"
    @dragover.prevent
    @drop.prevent="drop"
  >
    <p v-if="!selected" class="entry-drop-hint">{{ $t('myEntry.drop') }}</p>
    <div v-else class="entry-drop-actions">
      <a-select
        v-model:value="kind"
        :aria-label="$t('myEntry.choose')"
        class="min-w-48"
        :disabled="busy"
        :options="options"
        :placeholder="$t('myEntry.choose')"
      />
      <span v-if="busy">{{ $t('myEntry.uploading', { percent }) }}</span>
      <!-- 失败后同一类接着传，换一类就重新传。 -->
      <a-button
        v-else
        :disabled="!kind || (disabled && !failure)"
        @click="kind && upload(kind)"
      >
        {{ failure ? text('uploadAgain') : $t('personnel.upload') }}
      </a-button>
      <a-button @click="clear">{{ $t('myEntry.cancelUpload') }}</a-button>
    </div>
    <p v-if="failure" class="entry-drop-bad" role="alert">{{ failure }}</p>
    <p class="entry-drop-note">{{ $t('myEntry.private') }}</p>
  </section>
</template>

<style scoped>
/* 手机没有拖放，只留下照片去哪里的说明。 */
.entry-drop {
  padding: var(--os-s5);
  text-align: center;
  background: var(--os-sunken);
  border: var(--os-bw) dashed var(--os-line-control);
  border-radius: var(--os-r-md);

  @media (width <= 760px) {
    padding: 0;
    text-align: left;
    background: none;
    border: 0;
  }
}

.entry-drop p {
  margin: 0;
}

.entry-drop .entry-drop-hint {
  @media (width <= 760px) {
    display: none;
  }
}

/* 选好文件以后，类别、上传和取消排在一行。 */
.entry-drop-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
  justify-content: center;
}

.entry-drop .entry-drop-bad {
  margin-top: var(--os-s2);
  color: var(--os-bad);
}

/* 照片去哪里，手机和电脑都要看得到。 */
.entry-drop .entry-drop-note {
  margin-top: var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    margin-top: 0;
  }
}
</style>
