<script setup lang="ts">
// 表格格子里的一个状态，没有就空着，不写占位符号。
import type { Mark } from './roster-mark';

import { OsStatus } from '#/components/os';

defineProps<{
  /** 图形种类和文字。 */
  mark?: Mark;
}>();
</script>

<template>
  <OsStatus v-if="mark" :kind="mark.kind">{{ mark.text }}</OsStatus>
</template>
