<script setup lang="ts">
// 图45查看当前有效安排、改动和历史，交接单独取本单的可见内容。
import type { Row } from './list';

import { computed, onMounted } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { personnelLabel } from '#/api';
import { OsSteps } from '#/components/os';
import { PersonnelTag } from '#/views/app/personnel/shared';
import { DueMark, say, WideFacts } from '#/views/app/workflow/tickets';

import Followups from './followups.vue';
import { actionsFor, fieldsFor } from './list';
import { t } from './presentation';
import { dueDay, exitSteps } from './progress';
import Situation from './situation.vue';

const props = defineProps<{ row: Row }>(); // 本次获权原单
const emit = defineEmits<{ close: []; refresh: [] }>();
const [Drawer, drawer] = useVbenDrawer({
  openAutoFocus: true, // 打开后焦点进到侧栏里
  showConfirmButton: false,
  cancelText: t('close'),
  onOpenChange(open) {
    if (!open) emit('close');
  },
});
const steps = computed(() => exitSteps(props.row)); // 取消的单据没有步骤
// 只列本次返回的项目，原因用词典里的说法。
const facts = computed(() => {
  const { row } = props;
  return fieldsFor([row])
    .filter((x) => !['actions', 'progress', 'situation'].includes(x))
    .map((key) => {
      const value = row[key as 'effectiveOn'];
      const reason = key === 'exitReason' && value;
      return {
        key,
        label: t(key),
        value: reason ? personnelLabel('exitReason', reason) : value,
      };
    });
});
const handover = computed(() => actionsFor(props.row).includes('FOLLOWUP'));
onMounted(() => drawer.open());
</script>
<template>
  <Drawer class="w-[840px] max-w-full" :title="t('detail')">
    <div class="space-y-5 text-sm">
      <OsSteps
        v-if="steps.length > 0"
        :label="say('exitSteps.label')"
        :steps="steps"
      />
      <p class="flex flex-wrap items-center gap-3">
        <PersonnelTag :value="row.progress" />
        <DueMark :day="dueDay(row)" :today="row.today" />
      </p>
      <WideFacts :rows="facts" />
      <!-- 只在后端开放本单交接时读取。 -->
      <Situation :row="row" full />
      <p v-if="row.effectiveOn" class="text-muted-foreground">
        {{ t('accessTip') }}
      </p>
      <Followups v-if="handover" :row="row" @refresh="emit('refresh')" />
    </div>
  </Drawer>
</template>
