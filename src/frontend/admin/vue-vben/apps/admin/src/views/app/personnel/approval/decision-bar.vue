<script setup lang="ts">
// 所有审批共用确认、退回原因、冲突和未知结果处理。
import type { Decision, Tab, Ticket } from './desk';
import type { Pair } from './pair';

import { computed, ref } from 'vue';

import { $t } from '@vben/locales';

import { personnelCommand, personnelPaging, usePersonnel } from '#/api';

import { PersonnelReason } from '../shared';
import ActionBar from './action-bar.vue';
import { change, commands } from './desk';
import { t } from './labels';
import { useOutcome } from './outcome';
import { reviewPair } from './pair';
import { receiptFound, returnImpact } from './registry';

const props = defineProps<{
  pair?: Pair;
  ready: boolean;
  row: Ticket;
  tab: Tab;
}>();
const emit = defineEmits<{
  conflict: [message?: string];
  done: [];
  locked: [value: boolean];
}>();
const { approval, roster } = usePersonnel();
const reason = ref<InstanceType<typeof PersonnelReason>>();
const receive = computed(() => props.row.requiredAction === '确认接收');
const allowed = computed(() => commands(props.tab, props.row, props.ready));
// 有同意权限但资料还没核对完，说明为什么现在没有同意按钮。
const hint = computed(() =>
  props.tab === 'pending' &&
  !props.ready &&
  props.row.actions?.includes('APPROVE')
    ? $t('osEntry.approval.wait', { action: label('APPROVE') })
    : undefined,
);
let last: Omit<Decision, 'requestId'>; // 只保留内存中的本次操作

// 结果未知时只查本人已办或发起的记录。
async function lookup() {
  const tab = last.action === 'WITHDRAW' ? 'mine' : 'handled';
  const data = await approval.PersonnelApprovalDesk({
    tab,
    ...personnelPaging(),
    keyword: props.row.staffNo,
  });
  return receiptFound(props.row, last.action, data.items ?? [])
    ? { done: true as const, value: true }
    : { done: false as const };
}
const commit = personnelCommand<Omit<Decision, 'requestId'>, boolean>(
  async (input) => {
    await (props.pair && input.action === 'APPROVE'
      ? reviewPair(
          roster.ReviewPersonnelRecordPair,
          props.row,
          props.pair,
          input.requestId,
        )
      : change(approval, props.row, input));
    return true;
  },
  lookup,
);
const { busy, unknown, run } = useOutcome(emit);

// 已明确失败的退回保留填写，冲突则关闭并显示最新指引。
async function submit(action: string, note?: string) {
  if (!unknown.value && !allowed.value.includes(action)) return;
  if (!unknown.value) last = { action, reason: note };
  await run(() => commit(last), action === 'RETURN' && !unknown.value);
}

// 接收步骤复用审批协议，界面按业务命名。
function label(action: string) {
  if (!receive.value) return t(action);
  return t(action === 'RETURN' ? 'decline' : 'receive');
}
</script>

<template>
  <ActionBar
    v-if="allowed.length > 0 || unknown || hint"
    :hint="unknown ? undefined : hint"
  >
    <template v-if="unknown">
      <span role="status">{{ t('unknown') }}</span>
      <a-button :loading="busy" @click="submit(last.action)">
        {{ t('lookup') }}
      </a-button>
    </template>
    <template v-for="action in unknown ? [] : allowed" :key="action">
      <a-button
        v-if="action === 'RETURN'"
        :disabled="busy"
        @click="reason?.open()"
      >
        {{ label(action) }}
      </a-button>
      <a-popconfirm
        v-else
        :title="$t('personnelDesk.confirm', { action: label(action) })"
        @confirm="submit(action)"
      >
        <a-button type="primary" :loading="busy">{{ label(action) }}</a-button>
      </a-popconfirm>
    </template>
    <!-- 拒收与退回均须说明原因。 -->
    <PersonnelReason
      ref="reason"
      :title="receive ? t('decline') : t('returnTitle')"
      :label="t('returnReason')"
      :consequence="t(returnImpact(row))"
      :save="(note) => submit('RETURN', note)"
    />
  </ActionBar>
</template>
