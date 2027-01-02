<script setup lang="ts">
// 只列有值的项目。确定没有权限的写明没有权限，确定要有却没填的写没有记录，分不清的不显示。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import OsFacts from '../../../../components/os/os-facts.vue';
import OsStatus from '../../../../components/os/os-status.vue';
import Block from './block.vue';
import { display, resultKind, t } from './labels';

const props = defineProps<{
  always?: string[]; // 有权查看的必填项，没有值也要列出
  denied?: string[]; // 服务器没有给出查看权限的项目
  heading?: string; // 已翻译的分区标题，优先于 title
  title?: string; // 分区标题的词条名
  values: Record<string, boolean | number | string | undefined>; // 已按业务用途挑选的字段
}>();
// 长文字独占一行，短的两列排。
const look = (text: string) =>
  text.length > 24 ? 'desk-fields-text desk-fields-long' : 'desk-fields-text';
const rows = computed(() =>
  Object.entries(props.values)
    .map(([key, value]) => ({
      key,
      label: t(key),
      value: display(key, value),
      denied: props.denied?.includes(key),
      kind: resultKind(key, value),
      look: look(display(key, value)),
    }))
    .filter(
      (row) => row.value || row.denied || props.always?.includes(row.key),
    ),
);
</script>

<template>
  <Block v-if="rows.length > 0" :title="heading ?? (title && t(title))">
    <OsFacts class="desk-fields" :rows="rows">
      <!-- 核对结果带图形，其他内容按原文换行。 -->
      <template v-for="row in rows" :key="row.key" #[row.key]>
        <OsStatus v-if="row.kind" :kind="row.kind">{{ row.value }}</OsStatus>
        <span v-else-if="row.value" :class="row.look">{{ row.value }}</span>
        <template v-else>{{ $t('os.none') }}</template>
      </template>
    </OsFacts>
  </Block>
</template>

<style scoped>
/* 宽处排两列，手机上自动变成一列。 */
.desk-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(260px, 100%), 1fr));
  column-gap: var(--os-s6);
}

.desk-fields-text {
  white-space: pre-wrap;
}

/* 原因、说明这类长文字独占一行，从左边读起。 */
.desk-fields :deep(> div:has(.desk-fields-long)) {
  grid-column: 1 / -1;
  justify-content: flex-start;
}

.desk-fields :deep(dd:has(.desk-fields-long)) {
  text-align: left;
}
</style>
