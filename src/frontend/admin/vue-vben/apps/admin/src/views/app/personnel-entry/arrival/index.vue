<script setup lang="ts">
// 入职行操作的到岗入口。查验与正式入职、未入职均按原单办理。
import type { EntryRow } from '../list';

import { computed, onMounted, ref, watch } from 'vue';

import { useVbenModal } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { onPersonnelClear } from '#/api';
import { PersonnelReason, PersonnelState } from '#/views/app/personnel/shared';

import Reschedule from '../reschedule/index.vue';
import Check from './check.vue';
import { status, t } from './display';
import { useIssues } from './issues';
import Records from './records.vue';
import Notice from './notice.vue';
import { useArrival } from './workflow';

const props = defineProps<{ row: EntryRow; action: string; caseId?: string }>();
const emit = defineEmits<{ close: []; done: [] }>();
const flow = useArrival(props.row);
const issues = useIssues(flow);
const mismatch = ref<InstanceType<typeof PersonnelReason>>(); // 通知经办
const { guard, options, result, loaded, receipt, detail, form } = flow;
const { busy, pending, conflict, error } = guard;
const check = ref<InstanceType<typeof Check>>(); // 亲验表单
const absent = ref<InstanceType<typeof PersonnelReason>>(); // 确认未入职
const reason = ref(''); // 未入职说明
const change = ref(''); // 完成本次亲验才切换至按实改期
const changed = ref(false); // 保存过后回到原列表刷新
const [Modal, modal] = useVbenModal({
  footer: false,
  fullscreenButton: false,
  onBeforeClose: () => !busy.value && !pending.value,
  onOpenChange(open) {
    if (!open) finish();
  },
});

// 接受回执后刷新入职列表，重新填写只在原单新授权下操作。
function finish() {
  if (result.value || changed.value) emit('done');
  else emit('close');
}
onPersonnelClear(() => emit('close'));
onMounted(() => {
  modal.open();
  void load();
});

// 只有经办获权时读取原单提醒。
async function load() {
  await flow.load();
  if (!error.value) await issues.notices();
}

// 先补齐报到所需的实际日期与门店依据，再通知经办。
async function mismatchReason() {
  if (
    detail.value.actions?.includes('REPORT') &&
    options.value.actual &&
    !(await check.value?.validate())?.valid
  )
    return;
  mismatch.value?.open();
}

// 仅原事实已被受理时告知已通知。
async function notify(note: string) {
  await issues.mismatch(note);
  if (error.value) {
    if (!pending.value && !conflict.value)
      throw Object.assign(new Error('PER_INVALID'), { code: 400 });
    return;
  }
  changed.value = true;
  notification.success({ message: t('notified') });
}

// 未入职单独确认，确定失败时保留输入框。
async function cancelEntry(text: string) {
  reason.value = text;
  await flow.absent(text);
  if (error.value && !conflict.value && !pending.value)
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
}
// 只读回查经本次原请求受理的编制释放结果。
watch(
  result,
  (value) => {
    if (value === 'CANCELLED' && !receipt.value.confirmedBy)
      void flow.readResult();
  },
  { flush: 'post' },
);

// 表单校验后再判断实际日期。
async function confirm() {
  if (!(await check.value?.validate())?.valid) return;
  await flow.confirm();
  changed.value = !!detail.value.actualDay;
  if (flow.inspected.value && options.value.change && !error.value) {
    change.value = form.day;
    flow.view.value = {};
  }
}
const title = computed(() =>
  props.row.employeeName && options.value.inspect
    ? t('title', { name: props.row.employeeName })
    : t('case'),
);
const consequence = t('absentHint', {
  name: props.row.employeeName ?? '',
  day: props.row.effectiveOn ?? '',
  post: [props.row.storeName, props.row.positionName]
    .filter(Boolean)
    .join(' · '),
});
</script>

<template>
  <Reschedule
    v-if="change"
    :row="row"
    :actual="change"
    @done="finish"
    @close="finish"
  />
  <Modal v-else :title="title" class="w-[min(94vw,1120px)]">
    <PersonnelState
      :state="loaded ? 'ready' : error ? 'failed' : 'loading'"
      :message="error"
      @retry="load"
    >
      <Notice :guard="guard" @reload="load" />
      <!-- 办结后只显示结果，不能恢复证件入口。 -->
      <section v-if="result">
        <h3 class="mb-3 text-lg font-semibold">{{ status(result) }}</h3>
        <template v-if="result === 'CANCELLED'">
          <p>{{ t('noShow') }}</p>
          <p v-if="receipt.confirmedBy">
            {{ t('confirmedBy') }}　{{ receipt.confirmedBy }}
          </p>
          <p>{{ t('reason') }}　{{ reason }}</p>
          <p v-if="receipt.releasedSeats">{{ t('released') }}</p>
          <p class="mt-3">{{ t('refill') }}</p>
        </template>
      </section>
      <template v-else-if="!pending && !conflict">
        <Check v-if="options.inspect" ref="check" :flow="flow" />
        <Records :flow="flow" :issues="issues" @changed="changed = true" />
        <p v-if="options.actual" class="text-muted-foreground mt-4">
          {{ t('hint') }}
        </p>
      </template>
      <!-- 过期版本需先重读，查询期间无写操作。 -->
      <div class="mt-5 flex justify-end gap-2">
        <a-button :disabled="busy || pending" @click="modal.close()">{{
          t(result ? 'return' : 'cancel')
        }}</a-button>
        <a-button
          v-if="options.mismatch"
          :disabled="busy"
          @click="mismatchReason"
          >{{ t('mismatch') }}</a-button
        >
        <a-button
          v-if="options.absent"
          danger
          :disabled="busy"
          @click="absent?.open()"
          >{{ t('absent') }}</a-button
        >
        <a-button
          v-if="options.actual"
          type="primary"
          :loading="busy"
          :disabled="!options.arrive && !options.change"
          @click="confirm"
        >
          {{ t(form.day && form.day !== row.effectiveOn ? 'apply' : 'arrive') }}
        </a-button>
      </div>
    </PersonnelState>
  </Modal>
  <PersonnelReason
    v-if="options.mismatch"
    ref="mismatch"
    :title="t('notify')"
    :label="t('why')"
    :consequence="t(detail.takeoverRequired ? 'takeover' : 'wait')"
    :save="notify"
  />
  <PersonnelReason
    v-if="options.absent"
    ref="absent"
    :title="t('askAbsent')"
    :consequence="consequence"
    :save="cancelEntry"
  />
</template>
