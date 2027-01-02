<script setup lang="ts">
// 资料栏：左边项目、右边内容。没有值写「没有记录」，没权限写「没有权限查看」。
import { $t } from '@vben/locales';

import OsIcon from './os-icon.vue';

/** 一项资料。 */
export interface OsFact {
  /** 没有权限看这一项。此时不显示传入的值。 */
  denied?: boolean;
  /** 编号，也是自定义内容的插槽名。 */
  key: string;
  /** 项目名称。 */
  label: string;
  /** 内容。数字 0 是有效值。 */
  value?: null | number | string;
}

defineProps<{
  /** 按顺序列出的资料。 */
  rows: readonly OsFact[];
}>();

/** 空字符串和没给值都算没有记录。 */
function shown(value: OsFact['value']) {
  return value === undefined || value === null || value === ''
    ? $t('os.none')
    : value;
}
</script>
<template>
  <dl class="os-facts">
    <div v-for="row in rows" :key="row.key">
      <dt>{{ row.label }}</dt>
      <dd v-if="row.denied" class="os-facts-denied">
        <OsIcon name="lock" small />{{ $t('os.state.denied') }}
      </dd>
      <dd v-else>
        <slot :name="row.key" :row="row">{{ shown(row.value) }}</slot>
      </dd>
    </div>
  </dl>
</template>
<style scoped>
.os-facts {
  margin: 0;
  font-size: var(--os-t-sm);
}

.os-facts > div {
  display: flex;
  gap: var(--os-s4);
  justify-content: space-between;
  padding: var(--os-s1) 0;
}

.os-facts dt {
  flex: none;
  max-width: 45%;
  color: var(--os-ink-2);
}

.os-facts dd {
  min-width: 0;
  margin: 0;
  text-align: right;
  overflow-wrap: anywhere;
}

.os-facts .os-facts-denied {
  display: flex;
  gap: var(--os-s1);
  align-items: center;
  color: var(--os-ink-3);
}
</style>
