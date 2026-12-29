<script setup lang="ts">
// 列表展示完整流程，单据传入从零开始的当前步骤。
import { computed } from 'vue';

import { personnelLabel } from '../../../../api';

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
</script>

<template>
  <ol
    class="bg-card m-0 flex shrink-0 items-center overflow-x-auto rounded-md px-8 py-[18px]"
  >
    <li
      v-for="(label, i) in labels"
      :key="i"
      :aria-current="current === i ? 'step' : undefined"
      class="flex flex-1 items-center gap-2.5 whitespace-nowrap last:flex-none"
    >
      <span
        class="grid size-[30px] place-items-center rounded-full"
        :class="
          current === undefined || current === i
            ? 'bg-primary text-primary-foreground'
            : i < current
              ? 'bg-primary/10 text-primary'
              : 'bg-muted text-muted-foreground'
        "
      >
        {{ current !== undefined && i < current ? '✓' : i + 1 }}
      </span>
      <span class="font-medium">{{ label }}</span>
      <span
        v-if="i + 1 < labels.length"
        class="bg-border mr-4 h-px min-w-4 flex-1"
      ></span>
    </li>
  </ol>
</template>
