<script setup lang="ts">
// 计划改期直接从列表进入；按实改期必须已在原单亲验，实际日只读。
import type { EntryRow } from '../list';

import { computed, onMounted, ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { onPersonnelClear } from '#/api';

import OsChange from '../../../../components/os/os-change.vue';
import OsFacts from '../../../../components/os/os-facts.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import { field, t } from '../arrival/display';
import Notice from '../arrival/notice.vue';
import EntryFields from '../entry-fields.vue';
import { lockCase, lockPeriods, phase, useChange } from './change';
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
const { busy, pending, stalled, conflict } = guard;
// 结果未明时先留在窗口等，等久了允许离开。
const waiting = computed(() => pending.value && !stalled.value);
const fields = ref<InstanceType<typeof EntryFields>>(); // 日期与原因
const [Modal, modal] = useVbenModal({
  footer: false,
  fullscreenButton: false,
  onBeforeClose: () => !busy.value && !waiting.value,
  onOpenChange(open) {
    if (!open) finish();
  },
});

// 已留报到事实或提交后需要刷新列表。
function finish() {
  if (result.value || locked.value || pending.value || props.actual)
    emit('done');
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
const lock = computed(() => lockCase(proposal.value?.blocks, form.day));
const hint = computed(() => {
  const action = proposal.value?.action ?? '';
  if (recordable.value) return `${lock.value}Preview`;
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

// 写清是谁的日期，缺姓名时不拼半句话。
const who = computed(() => {
  const { employeeName: name, storeName, positionName } = props.row;
  const post = [storeName, positionName].filter(Boolean).join(' · ');
  return name && post ? $t('osEntry.arrival.who', { name, post }) : name;
});
// 原日期和新日期并列，没选之前写明还没选。
const dates = computed(() => [
  {
    label: t('plan'),
    before: props.row.effectiveOn,
    after: form.day || $t('osEntry.arrival.unpicked'),
  },
]);
// 改期和入职是两个结果，分两行写。
const outcomes = computed(() => {
  const { state, day, entryState } = result.value ?? {};
  return [
    { key: 'change', label: t('changeResult'), value: t(phase(state, true)) },
    ...(day ? [{ key: 'day', label: t('effectiveOn'), value: day }] : []),
    // 入职单状态有返回时才列出。
    ...(entryState
      ? [
          {
            key: 'entry',
            label: t('entryResult'),
            value: t(phase(entryState, false)),
          },
        ]
      : []),
  ];
});
// 新增占用和缺编制的日期，只列这次核对给出的。
const details = computed(() => {
  const { extraFrom: from, extraUntil: until, missing } = proposal.value ?? {};
  return [
    proposal.value?.noProbation ? t('noProbation') : '',
    from && until
      ? `${t('extra')} ${$t('osEntry.arrival.range', { from, until })}`
      : '',
    missing?.length ? `${t('missing')} ${missing.join('、')}` : '',
    periods.value.length > 0
      ? `${t('periods')} ${periods.value.join('、')}`
      : '',
    ready.value ? t('approvalHint') : '',
  ].filter(Boolean);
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
    <div class="reschedule">
      <Notice :guard="guard" :case-id="row.caseId" @reload="review" />
      <strong v-if="who" class="reschedule-who">{{ who }}</strong>
      <!-- 先读改期生效情况，再读原单执行。 -->
      <OsNotice v-if="locked" kind="warn">{{ t(lock) }}</OsNotice>
      <OsFacts v-else-if="result" :rows="outcomes" />
      <template v-else-if="!pending">
        <p v-if="actual">{{ t('checked') }}</p>
        <OsChange :rows="dates" :keep="$t('osEntry.arrival.keep')" />
        <EntryFields
          ref="fields"
          single-column
          :schema="schema"
          :values="{ ...form }"
          @change="Object.assign(form, $event)"
        />
        <!-- 资格、证件和新增日期的编制由本次预览给出。 -->
        <section
          v-if="current && proposal && !conflict"
          class="reschedule-check"
        >
          <OsNotice :kind="ready ? 'note' : 'warn'">{{ t(hint) }}</OsNotice>
          <p v-for="text in details" :key="text">{{ text }}</p>
          <Expiry v-if="model.check.value" :model="model" />
        </section>
      </template>
      <!-- 原请求未知时不提供再次送审。 -->
      <div class="reschedule-foot">
        <a-button :disabled="busy || waiting" @click="modal.close()">
          {{ t(result || locked || stalled ? 'return' : 'cancel') }}
        </a-button>
        <template v-if="!pending && !locked && !conflict">
          <a-button
            v-if="result || !actual || hint === 'CHECK_RESULTS'"
            :disabled="busy"
            @click="model.read"
          >
            {{ t(result ? 'query' : 'latestChange') }}
          </a-button>
          <!-- 能送审之前，核对新日期就是主按钮。 -->
          <a-button
            v-if="!result"
            :type="ready || recordable ? 'default' : 'primary'"
            :disabled="busy || !form.day"
            @click="review"
          >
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
    </div>
  </Modal>
</template>

<style scoped>
.reschedule,
.reschedule-check {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s3);
}

.reschedule p {
  margin: 0;
  color: var(--os-ink-2);
  overflow-wrap: anywhere;
}

.reschedule-who {
  font-size: var(--os-t-lg);
}

/* 手机上按钮平分宽度，放不下就换行。 */
.reschedule-foot {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}

.reschedule-foot > * {
  @media (width <= 760px) {
    flex: 1 1 auto;
    min-height: var(--os-ctl);
  }
}
</style>
