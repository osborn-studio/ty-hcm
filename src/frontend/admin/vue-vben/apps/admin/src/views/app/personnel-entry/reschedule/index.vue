<script setup lang="ts">
// 计划改期直接从列表进入；按实改期必须已在原单亲验，实际日只读。
import type { EntryRow } from '../list';

import { computed, onMounted, ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';

import { onPersonnelClear } from '#/api';

import { field, t } from '../arrival/display';
import Notice from '../arrival/notice.vue';
import EntryFields from '../entry-fields.vue';
import { lockPeriods, phase, useChange } from './change';
import Expiry from './expiry.vue';

const props = defineProps<{
  action?: string;
  actual?: string;
  caseId?: string;
  row: EntryRow;
}>();
const emit = defineEmits<{ close: []; done: [] }>();
const model = useChange(props.row, props.actual);
const { form, guard, result, current, ready, proposal, locked, recordable } =
  model;
const { busy, pending, conflict } = guard;
const fields = ref<InstanceType<typeof EntryFields>>(); // 日期与原因
const [Modal, modal] = useVbenModal({
  footer: false,
  fullscreenButton: false,
  onBeforeClose: () => !busy.value && !pending.value,
  onOpenChange(open) {
    if (!open) finish();
  },
});

// 已留报到事实或提交后需要刷新列表。
function finish() {
  if (result.value || locked.value || props.actual) emit('done');
  else emit('close');
}
onPersonnelClear(() => emit('close'));
onMounted(() => {
  modal.open();
  if (props.actual) void model.preview();
});

// 只展示有权调整的试用期，日期变更后必须再次预览。
const schema = computed(() => {
  const date = {
    ...field('day', 'DatePicker', !!props.actual || busy.value),
    label: t(props.actual ? 'day' : 'newDay'),
  };
  const period =
    proposal.value?.probationEnd && !proposal.value.noProbation
      ? [field('probationEnd', 'DatePicker', busy.value)]
      : [];
  return [date, ...period, field('reason', 'Textarea', busy.value)];
});
const periods = computed(() => lockPeriods(proposal.value?.blocks));
const hint = computed(() => {
  const action = proposal.value?.action ?? '';
  if (recordable.value) return 'lockedPreview';
  if (ready.value) return props.actual ? 'ACTUAL' : 'PLAN';
  return [
    'CHECK_EXPIRY',
    'CHECK_RESULTS',
    'RETURN_FIRST',
    'WAIT_LOCK',
    'WAIT_SEATS',
  ].includes(action)
    ? action
    : 'DENY';
});

// 提交前刷新输入，变化的日期不会使用旧预览。
async function send() {
  const validation = await fields.value?.validate();
  if (!validation?.valid) return;
  if (recordable.value) await model.recordLock();
  else if (ready.value) await model.submit();
}
// 原因尚未填写时也允许先核对日期。
async function review() {
  await fields.value?.flush();
  await model.preview();
}
</script>

<template>
  <Modal
    :title="t(actual ? 'actualTitle' : 'planTitle')"
    class="w-[min(94vw,680px)]"
  >
    <Notice :guard="guard" @reload="review" />
    <!-- 先读改期生效情况，再读原单执行。 -->
    <a-alert v-if="locked" show-icon type="warning" :message="t('locked')" />
    <a-descriptions v-else-if="result" bordered size="small" :column="1">
      <a-descriptions-item :label="t('changeResult')">
        {{ t(phase(result.state, true)) }}
      </a-descriptions-item>
      <a-descriptions-item v-if="result.day" :label="t('effectiveOn')">
        {{ result.day }}
      </a-descriptions-item>
      <a-descriptions-item v-if="result.entryState" :label="t('entryResult')">
        {{ t(phase(result.entryState, false)) }}
      </a-descriptions-item>
    </a-descriptions>
    <template v-else-if="!pending">
      <p v-if="actual" class="mb-3">{{ t('checked') }}</p>
      <p class="mb-4">{{ t('originalDay') }} {{ row.effectiveOn }}</p>
      <EntryFields
        ref="fields"
        :schema="schema"
        :values="{ ...form }"
        @change="Object.assign(form, $event)"
      />
      <!-- 资格、证件和新增日期的编制由本次预览给出。 -->
      <section v-if="current && proposal && !conflict" class="grid gap-3">
        <a-alert
          show-icon
          :type="ready ? 'info' : 'warning'"
          :message="t(hint)"
        />
        <p v-if="proposal.noProbation">{{ t('noProbation') }}</p>
        <p v-if="proposal.extraFrom && proposal.extraUntil">
          {{ t('extra') }} {{ proposal.extraFrom }} — {{ proposal.extraUntil }}
        </p>
        <p v-if="proposal.missing?.length">
          {{ t('missing') }} {{ proposal.missing.join('、') }}
        </p>
        <p v-if="periods.length > 0">
          {{ t('periods') }} {{ periods.join('、') }}
        </p>
        <Expiry v-if="model.check.value" :model="model" />
        <p v-if="ready" class="text-muted-foreground">
          {{ t('approvalHint') }}
        </p>
      </section>
    </template>
    <!-- 原请求未知时不提供再次送审。 -->
    <div class="mt-5 flex flex-wrap justify-end gap-2">
      <a-button :disabled="busy || pending" @click="modal.close()">
        {{ t(result || locked ? 'return' : 'cancel') }}
      </a-button>
      <template v-if="!pending && !locked && !conflict">
        <a-button
          v-if="result || !actual || hint === 'CHECK_RESULTS'"
          :disabled="busy"
          @click="model.read"
        >
          {{ t(result ? 'query' : 'latestChange') }}
        </a-button>
        <a-button v-if="!result" :disabled="busy || !form.day" @click="review">
          {{ t('preview') }}
        </a-button>
        <a-button
          v-if="ready || recordable"
          type="primary"
          :loading="busy"
          @click="send"
        >
          {{ t(recordable ? 'recordLock' : 'resubmit') }}
        </a-button>
      </template>
    </div>
  </Modal>
</template>
