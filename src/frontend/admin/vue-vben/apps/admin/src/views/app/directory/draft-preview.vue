<script setup lang="ts">
// 保存以前的核对：改了哪几项、现在和之后各是什么，停用时说明会被什么拦住。
import type { DirectoryOptions, Resource, Row } from './model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { OsChange, OsNotice } from '#/components/os';

import { draftRows } from './draft-rows';
import { messages } from './locales';
import { useWords } from './words';

const props = defineProps<{
  /** 哪一类目录。 */
  kind: Resource;
  /** 打开时的资料。 */
  old: Row;
  /** 有权看到的关联目录。 */
  options: DirectoryOptions;
  /** 正在改的草稿。 */
  row: Row;
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const w = useWords();

// 字段名、类型和启停各有各的词条，表格和侧栏保持同一种说法。
function word(key: string) {
  if (key.startsWith('kind.')) return t(key);
  if (['no', 'off', 'on', 'yes'].includes(key)) return w(`value.${key}`);
  if (['outside', 'outsidePost', 'unread'].includes(key)) return w(key);
  if (key === 'description' && props.kind === 'user') return w('field.notes');
  return w(`field.${key}`);
}
const rows = computed(() =>
  draftRows(props, { options: props.options, t: word }),
);
// 只有这次把启用改成停用才提醒。
const stopping = computed(
  () =>
    (props.kind === 'org' || props.kind === 'position') &&
    props.old.status === 'ON' &&
    props.row.status === 'OFF',
);
</script>
<template>
  <section v-if="rows.length > 0" class="draft-preview" data-testid="draft">
    <h3>{{ w('draft.title', { n: rows.length }) }}</h3>
    <!-- 停用的条件写在表格上面，先看到再保存。 -->
    <OsNotice v-if="stopping" data-testid="draft-off" kind="warn">
      {{ w(`draft.off.${kind}`) }}
    </OsNotice>
    <OsChange :keep="w('draft.keep')" :rows="rows" />
  </section>
</template>
<style scoped>
.draft-preview {
  display: grid;
  gap: var(--os-s2);
  padding: var(--os-s3) 0;
}

.draft-preview h3 {
  margin: 0;
  font-weight: var(--os-w-bold);
}
</style>
