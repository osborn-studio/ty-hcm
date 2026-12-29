<script setup lang="ts">
// 图45查看当前有效安排、改动和历史，交接单独取本单的可见内容。
import type { Row } from './list';

import { computed, onMounted } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { personnelLabel } from '#/api';
import { PersonnelTag } from '#/views/app/personnel/shared';

import Followups from './followups.vue';
import { actionsFor, fieldsFor } from './list';
import { t } from './presentation';
import Situation from './situation.vue';

const props = defineProps<{ row: Row }>(); // 本次获权原单
const emit = defineEmits<{ close: []; refresh: [] }>();
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  cancelText: t('close'),
  onOpenChange(open) {
    if (!open) emit('close');
  },
});
const fields = computed(() =>
  fieldsFor([props.row]).filter(
    (x) => !['actions', 'progress', 'situation'].includes(x),
  ),
);
const handover = computed(() => actionsFor(props.row).includes('FOLLOWUP'));
onMounted(() => drawer.open());
</script>
<template>
  <Drawer class="w-[840px] max-w-full" :title="t('detail')">
    <div class="space-y-5">
      <PersonnelTag :value="row.progress" />
      <dl class="grid grid-cols-2 gap-3">
        <div v-for="key in fields" :key="key" class="flex gap-3">
          <dt class="text-muted-foreground">{{ t(key) }}</dt>
          <dd>
            {{
              key === 'exitReason' && row.exitReason
                ? personnelLabel('exitReason', row.exitReason)
                : row[key]
            }}
          </dd>
        </div>
      </dl>
      <!-- 只在后端开放本单交接时读取。 -->
      <Situation :row="row" full />
      <p v-if="row.effectiveOn" class="text-muted-foreground">
        {{ t('accessTip') }}
      </p>
      <Followups v-if="handover" :row="row" @refresh="emit('refresh')" />
    </div>
  </Drawer>
</template>
