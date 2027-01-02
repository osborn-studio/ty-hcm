<script setup lang="ts">
// 到期提醒：过期用红，三天内用棕黄，都带图形和文字。
import { computed } from 'vue';

import { OsStatus } from '#/components/os';

import { dueOf } from './progress';
import { say } from './text';

const props = defineProps<{
  day?: string; // 最后一天
  today?: string; // 公司当天
}>();
const due = computed(() => dueOf(props.day, props.today));
</script>
<template>
  <OsStatus v-if="due" :kind="due.kind">
    {{ say(`due.${due.key}`, { count: due.count }) }}
  </OsStatus>
</template>
