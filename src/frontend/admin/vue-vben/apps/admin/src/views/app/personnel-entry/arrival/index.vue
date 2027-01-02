<script setup lang="ts">
// 入职行操作的到岗入口。查验与正式入职、未入职均按原单办理。
import type { EntryRow } from '../list';

import { computed, onMounted, ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { onPersonnelClear } from '#/api';
import { PersonnelReason, PersonnelState } from '#/views/app/personnel/shared';

import OsFacts from '../../../../components/os/os-facts.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import OsStatus from '../../../../components/os/os-status.vue';
import Reschedule from '../reschedule/index.vue';
import Check from './check.vue';
import { status, t, unread } from './display';
import { useIssues } from './issues';
import Notice from './notice.vue';
import Records from './records.vue';
import { useArrival } from './workflow';

const props = defineProps<{ action: string; caseId?: string; row: EntryRow }>();
const emit = defineEmits<{ close: []; done: [] }>();
const flow = useArrival(props.row);
const issues = useIssues(flow);
const mismatch = ref<InstanceType<typeof PersonnelReason>>(); // 通知经办
const { guard, options, result, loaded, receipt, detail, form } = flow;
const { busy, pending, stalled, conflict, error } = guard;
// 结果未明时先留在窗口等，等久了允许离开，原单仍按待核保留。
const waiting = computed(() => pending.value && !stalled.value);
const check = ref<InstanceType<typeof Check>>(); // 亲验表单
const absent = ref<InstanceType<typeof PersonnelReason>>(); // 确认未入职
const reason = ref(''); // 未入职说明
const change = ref(''); // 完成本次亲验才切换至按实改期
const changed = ref(false); // 保存过后回到原列表刷新
const [Modal, modal] = useVbenModal({
  footer: false,
  fullscreenButton: false,
  onBeforeClose: () => !busy.value && !waiting.value,
  onOpenChange(open) {
    if (!open) finish();
  },
});

// 接受回执后刷新入职列表，重新填写只在原单新授权下操作。
function finish() {
  if (result.value || changed.value || pending.value) emit('done');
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
  if (detail.value.actions?.includes('REPORT') && options.value.actual) {
    const result_ = await check.value?.validate();
    if (!result_?.valid) return;
  }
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
// 表单校验后再判断实际日期。
async function confirm() {
  const validation = await check.value?.validate();
  if (!validation?.valid) return;
  await flow.confirm();
  changed.value = !!detail.value.actualDay;
  if (flow.inspected.value && options.value.change && !error.value) {
    change.value = form.day;
    flow.view.value = {};
  }
}
// 查验时标题带上姓名，其他动作用统一标题。
const title = computed(() =>
  props.row.employeeName && options.value.inspect
    ? t('title', { name: props.row.employeeName })
    : t('case'),
);
// 门店和岗位连成一个去处，缺一项就只写另一项。
const post = [props.row.storeName, props.row.positionName]
  .filter(Boolean)
  .join(' · ');
const consequence = t('absentHint', {
  name: props.row.employeeName ?? '',
  day: props.row.effectiveOn ?? '',
  post,
});

// 先说清是谁、哪天、到哪里，缺姓名或日期时不拼半句话。
const lead = computed(() => {
  const { employeeName: name, effectiveOn: day } = props.row;
  if (!name || !day) return '';
  return post
    ? $t('osEntry.arrival.leadPost', { name, day, post })
    : $t('osEntry.arrival.lead', { name, day });
});

// 办结结果配图形：办成是对勾，没办成是问题。
const outcome = computed(() => {
  if (result.value === 'APPLIED') return 'good';
  return ['BLOCKED', 'LOCKED'].includes(result.value) ? 'bad' : 'note';
});
// 取消结果只写确认人和原因。
const cancelled = computed(() => [
  ...(receipt.value.confirmedBy
    ? [
        {
          key: 'by',
          label: t('confirmedBy'),
          value: receipt.value.confirmedBy,
        },
      ]
    : []),
  { key: 'reason', label: t('reason'), value: reason.value },
]);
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
      :message="unread(error)"
      @retry="load"
    >
      <div class="arrival">
        <Notice :guard="guard" :case-id="row.caseId" @reload="load" />
        <!-- 办结后只显示结果，不能恢复证件入口。 -->
        <section v-if="result" class="arrival-result">
          <h3>
            <OsStatus :kind="outcome">{{ status(result) }}</OsStatus>
          </h3>
          <template v-if="result === 'CANCELLED'">
            <p>{{ t('noShow') }}</p>
            <OsFacts :rows="cancelled" />
            <p v-if="receipt.releasedSeats">{{ t('released') }}</p>
            <OsNotice>{{ t('refill') }}</OsNotice>
          </template>
        </section>
        <template v-else-if="!pending && !conflict">
          <div v-if="lead" class="arrival-lead">
            <strong>{{ lead }}</strong>
            <p v-if="options.inspect">{{ $t('osEntry.arrival.checks') }}</p>
          </div>
          <Check v-if="options.inspect" ref="check" :flow="flow" />
          <Records :flow="flow" :issues="issues" @changed="changed = true" />
          <p v-if="options.confirm" class="arrival-hint">{{ t('hint') }}</p>
        </template>
        <!-- 过期版本需先重读，查询期间无写操作。 -->
        <div class="arrival-foot">
          <a-button :disabled="busy || waiting" @click="modal.close()">
            {{ t(result || stalled ? 'return' : 'cancel') }}
          </a-button>
          <a-button
            v-if="options.mismatch"
            :disabled="busy"
            @click="mismatchReason"
          >
            {{ t('mismatch') }}
          </a-button>
          <a-button
            v-if="options.absent"
            danger
            :disabled="busy"
            @click="absent?.open()"
          >
            {{ t('absent') }}
          </a-button>
          <a-button
            v-if="options.confirm"
            type="primary"
            class="arrival-main"
            :loading="busy"
            :disabled="!options.arrive && !options.change"
            @click="confirm"
          >
            {{
              t(form.day && form.day !== row.effectiveOn ? 'apply' : 'arrive')
            }}
          </a-button>
        </div>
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

<style scoped>
.arrival,
.arrival-result {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s4);
}

.arrival p {
  margin: 0;
}

.arrival-result h3 {
  margin: 0;
}

.arrival-result h3 :deep(.os-status) {
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
}

.arrival-lead {
  display: grid;
  gap: var(--os-s1);
}

.arrival-lead strong {
  font-size: var(--os-t-lg);
}

.arrival-lead p,
.arrival-hint {
  color: var(--os-ink-2);
}

.arrival-hint {
  font-size: var(--os-t-sm);
}

/* 操作条贴在弹窗底部，抵掉弹窗自己的内边距。手机上次要按钮平分一行，主按钮独占最后一行。 */
.arrival-foot {
  position: sticky;
  bottom: calc(-1 * var(--os-s3));
  z-index: 10;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  padding: var(--os-s2) 0 var(--os-s3);
  background: var(--os-surface);
}

.arrival-foot > * {
  @media (width <= 760px) {
    flex: 1 1 auto;
    min-height: var(--os-ctl);
  }
}

.arrival-foot .arrival-main {
  @media (width <= 760px) {
    flex: 1 0 100%;
  }
}
</style>
