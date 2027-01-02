<script setup lang="ts">
// 调店确认、异动、离职、改期与更正使用同一张获权对照。
import type { CompareReply, Comparison } from './comparison';
import type { Ticket } from './desk';
import type { Pair } from './pair';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { personnelLabel, personnelMessage, usePersonnel } from '#/api';

import OsNotice from '../../../../components/os/os-notice.vue';
import {
  PersonnelCompare,
  PersonnelHandover,
  PersonnelHistory,
  PersonnelPhoto,
  PersonnelState,
  PersonnelSteps,
} from '../shared';
import Block from './block.vue';
import {
  applicationReason,
  changes,
  currentTicket,
  employeeFields,
} from './comparison';
import { deskTime, target } from './desk';
import Fields from './fields.vue';
import { displayComparison, t } from './labels';
import PairPanel from './pair-panel.vue';
import { splitChanges, withheld } from './points';
import ReviewChecks from './review-checks.vue';
import Revised from './revised.vue';

const props = defineProps<{ row: Ticket; zone: string }>();
const emit = defineEmits<{
  pair: [value: Pair];
  ready: [value: boolean];
  ticket: [value: Ticket];
}>();
const api = usePersonnel();
const record = shallowRef<CompareReply>(); // 接收仅使用此处的四项
const detail = shallowRef<Comparison>(); // 终审专用
const error = ref(''); // 已转译错误
const pay =
  shallowRef<Awaited<ReturnType<typeof api.move.ReadPersonnelMovePay>>>();
const proof = computed(() => detail.value?.proof); // 受控证明
const receiving = computed(() => props.row.requiredAction === '确认接收');
const steps = computed(() =>
  props.row.step === 2
    ? ['submitted', 'receiving', 'approve']
    : ['submitted', 'approve'],
);

// 不允许把终审投影挂载到接收店。
async function load() {
  emit('ready', false);
  error.value = '';
  try {
    const reply = await api.approval.ReadPersonnelPageCompare(
      target(props.row),
    );
    if (receiving.value) {
      emit('ready', true);
    } else {
      await finalReview(reply.comparison);
    }
    record.value = reply;
  } catch (error_) {
    error.value = personnelMessage(error_, 'failed');
  }
}
onMounted(load);

// 只有薪资对照标记存在才另读金额，未拿到两侧金额不开放批准。
async function finalReview(data?: Comparison) {
  if (!data) throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  detail.value = data;
  emit('ticket', currentTicket(props.row, data));
  if (data.payComparison) {
    pay.value = await api.move.ReadPersonnelMovePay({
      caseId: props.row.caseId,
      requestId: crypto.randomUUID(),
    });
    if (!pay.value.before || !pay.value.after) return;
  }
  // 身份证件更正必须看到证明；合并需完成两份独立核对。
  emit('ready', !data.pair && data.kind !== 'IDENTITY' && !data.proof);
}

const locator = computed(() => ({
  caseId: props.row.caseId,
  assetId: proof.value?.assetId,
  edition: proof.value?.edition,
}));

// 只有真实展示后后端接受凭据才能批准。
async function shown(readKey: string) {
  await api.verify.AckApprovalOriginal({ ...locator.value, readKey });
  emit('ready', true);
}

// 只将枚举交由已登记的业务词条翻译。
function text(key: string, value?: string) {
  if (
    !value ||
    !['exitReason', 'relation', 'status'].includes(key) ||
    !/^\w+$/.test(value)
  )
    return displayComparison(key, value);
  return personnelLabel(key as 'exitReason' | 'relation' | 'status', value);
}
// 复用离职列表的类别词条。
const reason = computed(() =>
  applicationReason(props.row, detail.value?.reason, (value) =>
    personnelLabel('exitReason', value),
  ),
);
// 变化表只放真正要改的，不变的另外列，一眼看清这次批准什么。
const moves = computed(() =>
  splitChanges(changes(detail.value ?? {}, pay.value)),
);
// 两家店分别授权，没有权限的一侧写明，不当作没有记录。
function side(
  row: ReturnType<typeof changes>[number],
  name: 'after' | 'before',
) {
  return withheld(detail.value ?? {}, row.key, name)
    ? $t('os.state.denied')
    : text(row.key, row[name]);
}
const comparison = computed(() =>
  moves.value.changed.map((row) => ({
    label: t(row.key),
    before: side(row, 'before'),
    after: side(row, 'after'),
  })),
);
const kept = computed(() =>
  Object.fromEntries(
    moves.value.kept.map((row) => [row.key, text(row.key, row.before)]),
  ),
);
// 工资两边没有读全时不开放同意，页面上要说清楚。
const partial = computed(
  () => detail.value?.payComparison && !(pay.value?.before && pay.value?.after),
);
</script>

<template>
  <PersonnelState
    :state="record ? 'ready' : error ? 'failed' : 'loading'"
    :message="error"
    @retry="load"
  >
    <template v-if="record">
      <PersonnelSteps
        v-if="!receiving"
        :steps="steps.map(t)"
        :current="steps.length - 1"
      />
      <Revised v-if="detail && !receiving" :detail="detail" />
      <Fields title="employee" :values="employeeFields(record)" />
      <OsNotice v-if="receiving">{{ t('receiptHint') }}</OsNotice>
      <!-- 只有独立终审使用对照、编制、交接、材料和历史，变化表放最前。 -->
      <template v-else-if="detail">
        <Block v-if="comparison.length > 0" :title="t('beforeAfter')">
          <PersonnelCompare :rows="comparison" />
        </Block>
        <OsNotice v-if="partial" kind="bad">
          {{ $t('osEntry.approval.payPartial') }}
        </OsNotice>
        <OsNotice v-if="detail.restore">{{ t('restoreHint') }}</OsNotice>
        <Fields :heading="$t('osEntry.approval.same')" :values="kept" />
        <!-- 申请原因和复核结论。 -->
        <Fields
          :values="{
            reason,
            explanation: detail.explanation,
            originalCaseId: detail.originalCaseId,
            lockCheck: detail.lockCheck,
            recheck: detail.checks?.recheck,
            replacement: detail.checks?.replacement,
          }"
        />
        <ReviewChecks :detail="detail" />
        <PairPanel
          v-if="detail.pair"
          :row="row"
          :detail="detail"
          @ready="emit('ready', $event)"
          @pair="emit('pair', $event)"
        />
        <PersonnelHandover :rows="detail.handovers ?? []" />
        <!-- 更正证明沿用审批受控画布，不能读取其他附件。 -->
        <PersonnelPhoto
          v-if="proof?.assetId && proof.edition"
          :label="t('proof')"
          :read="() => api.verify.ViewApprovalOriginal(locator)"
          :shown="shown"
        />
        <PersonnelHistory
          :rows="
            detail.records?.map((r) => ({ ...r, at: deskTime(r.at, zone) })) ??
            []
          "
        />
      </template>
    </template>
  </PersonnelState>
</template>
