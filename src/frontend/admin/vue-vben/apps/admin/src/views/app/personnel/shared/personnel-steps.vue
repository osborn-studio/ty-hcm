<script setup lang="ts">
// 列表展示完整流程，单据传入从零开始的当前步骤。
import type { OsStep } from '../../../../components/os/os-steps.vue';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { personnelLabel } from '../../../../api';
import OsSteps from '../../../../components/os/os-steps.vue';

const props = defineProps<{
  current?: number; // 不传时展示全部步骤
  steps?: string[]; // 业务页传入本地化短流程
}>();
const labels = computed(
  () =>
    props.steps ??
    ['ISSUE', 'FILL', 'VERIFY', 'APPROVE', 'ARRIVE', 'JOIN'].map((step) =>
      personnelLabel('step', step),
    ),
);

// 没有单据时只介绍流程，每一步都按还没到处理。
function stateOf(index: number): OsStep['state'] {
  if (props.current === undefined || index > props.current) return 'wait';
  return index === props.current ? 'now' : 'done';
}
const rows = computed(() =>
  labels.value.map((title, index) => ({
    key: String(index),
    state: stateOf(index),
    title,
  })),
);
</script>

<template>
  <OsSteps
    :class="{ 'personnel-steps-plain': current === undefined }"
    :label="$t('personnel.stepsLabel')"
    :steps="rows"
  />
</template>

<style scoped>
/* 手机摘要只写当前一步，没有当前一步时整条不显示。 */
.personnel-steps-plain {
  @media (width <= 760px) {
    display: none;
  }
}
</style>
