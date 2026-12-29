<script setup lang="ts">
// 只根据本次待办可读内容显示接收或审批面板。
import type { Ticket } from '../personnel/approval/desk';

import { onBeforeUnmount, shallowRef, ref, watch } from 'vue';

import { personnelMessage, usePersonnel } from '#/api';

import Fields from '../personnel/approval/fields.vue';
import { dailySession } from '../personnel/roster-daily';
import { PersonnelState } from '../personnel/shared';
import Checks from './checks.vue';
import { review } from './review';
import { problems } from './rules';

const props = defineProps<{ row: Ticket; zone?: string }>();
const emit = defineEmits<{ ready: [ready: boolean] }>();
const result = shallowRef<Awaited<ReturnType<typeof review>>>();
const error = ref('');
const session = dailySession();
const api = usePersonnel(clear);

// 任何一次重读都先销毁工资和原记录。
function clear() {
  session.clear();
  error.value = '';
  result.value = undefined;
  emit('ready', false);
}

// 只为当前版本开放确认。
async function load() {
  clear();
  const valid = session.start();
  try {
    const data = await review(
      props.row,
      api.approval.ReadPersonnelPageCompare,
      api.move.ReadPersonnelMovePay,
    );
    if (!valid()) return;
    result.value = data;
    const { comparison, name, staffNo, date, position } = data.reply;
    emit(
      'ready',
      comparison
        ? !problems(comparison).blocked
        : Boolean(name && staffNo && date && position),
    );
  } catch (e) {
    if (valid()) error.value = personnelMessage(e);
  }
}
watch(() => props.row, load, { immediate: true });
onBeforeUnmount(() => session.clear());
</script>

<template>
  <PersonnelState
    :state="result ? 'ready' : error ? 'failed' : 'loading'"
    :message="error"
    @retry="load"
  >
    <div v-if="result" class="flex flex-col gap-4">
      <Fields
        :values="{
          employeeName: result.reply.name,
          staffNo: result.reply.staffNo,
          effectiveOn: result.reply.date,
          position: result.reply.position,
        }"
      />
      <Checks
        v-if="result.reply.comparison"
        :detail="result.reply.comparison"
        :pay="result.pay"
        :zone="zone"
      />
    </div>
  </PersonnelState>
</template>
