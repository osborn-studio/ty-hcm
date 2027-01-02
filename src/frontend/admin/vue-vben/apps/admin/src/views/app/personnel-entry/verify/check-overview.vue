<script setup lang="ts">
// 核验单只展示后端给出的摘要、工号检查结果与用工安排名称。
import type { View } from './decision';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { PersonnelHistory } from '#/views/app/personnel/shared';

import OsCard from '../../../../components/os/os-card.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import EntryMasked from '../entry-masked.vue';
import { arrangement, preflight } from './checks';
import { label, verificationTime } from './display';
import FactGrid from './fact-grid.vue';

const props = defineProps<{
  busy: boolean; // 禁用转交
  top?: boolean; // 顶部人员栏
  view: View; // 当前原单授权摘要
}>();
defineEmits<{
  action: [name: 'EDIT_JOB' | 'EDIT_PROXY' | 'TAKEOVER'];
  pause: [];
  reload: [];
}>();
// 已绑定原档案时继续本单，需转回原账号的专号走独立核实。
const record = computed(() => {
  const { duplicate, duplicateActions } = props.view;
  if (!duplicate || !['EXISTING', 'REHIRE'].includes(duplicate)) return;
  if (!duplicateActions?.includes(duplicate)) return 'linked';
  return duplicate === 'REHIRE' ? 'byRehire' : 'byRecord';
});
const check = computed(() => preflight(props.view));
// 名称由本页词条给出，只列有值的用工安排。
const terms = computed(() =>
  arrangement(props.view).map((row) => ({ ...row, label: label(row.key) })),
);
const pay = computed(() => terms.value.find((row) => row.item)); // 送审后工资只有遮住的一项
const can = (key: string) => props.view.actions?.includes(key);

// 共用的申请信息只呈现实际存在的字段。
const info = computed(() => {
  const {
    employeeName,
    mode,
    submittedAt,
    handler,
    confirmation,
    proxyReason,
  } = props.view;
  const writer = mode && label(mode === 'PROXY' ? 'proxy' : 'self');
  const values = {
    employee: employeeName,
    writer,
    submittedAt: verificationTime(submittedAt, props.view.zone),
    handler,
    proxyReview: mode === 'PROXY' ? confirmation : undefined,
    proxyReason,
  };
  // 后端没给的项目不显示，不留空行。
  return Object.entries(values).flatMap(([key, value]) =>
    value ? [{ key, label: label(key), value }] : [],
  );
});

// 查重、工号、编制和待办事项排成一组，有问题的用问题样式。
const notices = computed(() => {
  const { match, number, capacity, saveFirst, issues } = check.value;
  const linked = record.value === 'linked';
  return [
    match && {
      kind: match.word === 'clear' ? ('good' as const) : ('note' as const),
      text: label(linked ? 'linked' : match.word),
    },
    number && {
      kind: number.ready ? ('note' as const) : ('warn' as const),
      text: label(number.word),
    },
    // 没有剩余编制时按不能提交提醒。
    capacity && {
      kind: capacity.count === '0' ? ('bad' as const) : ('note' as const),
      text: label(capacity.word, capacity),
    },
    saveFirst && { kind: 'note' as const, text: label('saveFirst') },
    ...issues.map((word) => ({ kind: 'bad' as const, text: label(word) })),
  ].filter((row) => !!row);
});
// 只有查重没做完或有阻碍时才需要重新检查。
const recheckable = computed(
  () => check.value.blocked || check.value.match?.word === 'checkAgain',
);
const history = computed(
  () =>
    props.view.records?.map((row) => ({
      at: verificationTime(row.at, props.view.zone),
      actor: row.handler,
      action: row.action,
    })) ?? [],
);
</script>
<template>
  <FactGrid v-if="top && info.length > 0" class="overview-top" :rows="info" />
  <template v-if="!top">
    <div v-if="can('TAKE_OVER') || can('EDIT_PROXY')" class="overview-actions">
      <a-button
        v-if="can('TAKE_OVER')"
        :disabled="busy"
        @click="$emit('action', 'TAKEOVER')"
      >
        {{ label('takeover') }}
      </a-button>
      <a-button
        v-if="can('EDIT_PROXY')"
        :disabled="busy"
        @click="$emit('action', 'EDIT_PROXY')"
      >
        {{ label('editProxy') }}
      </a-button>
    </div>
    <OsCard v-if="terms.length > 0" :title="label('arrangement')">
      <template v-if="can('EDIT_JOB')" #extra>
        <a-button
          type="link"
          :disabled="busy"
          @click="$emit('action', 'EDIT_JOB')"
        >
          {{ label('editJob') }}
        </a-button>
      </template>
      <FactGrid :rows="terms">
        <template v-if="pay" #[pay.key]>
          <EntryMasked
            :case-id="view.target?.caseId"
            :item="pay.key"
            :label="pay.label"
            :unit="pay.unit"
          />
        </template>
      </FactGrid>
    </OsCard>
    <!-- 查重结论不附带候选原始载荷，预检阻碍不会修改任何逐项结论。 -->
    <OsCard v-if="notices.length > 0" :title="$t('osEntry.verify.checks')">
      <div class="overview-checks">
        <OsNotice v-for="row in notices" :key="row.text" :kind="row.kind">
          {{ row.text }}
        </OsNotice>
      </div>
      <div v-if="record && record !== 'linked'" class="overview-owner">
        <p>{{ label('ownership') }}</p>
        <a-button :disabled="busy" @click="$emit('pause')">
          {{ label(record) }}
        </a-button>
      </div>
      <a-button
        v-if="recheckable"
        class="overview-again"
        :disabled="busy"
        @click="$emit('reload')"
      >
        {{ label('recheck') }}
      </a-button>
    </OsCard>
    <details v-if="history.length > 0" class="overview-history">
      <summary>{{ label('history') }}</summary>
      <PersonnelHistory :rows="history" />
    </details>
  </template>
</template>
<style scoped>
.overview-top,
.overview-history {
  padding: var(--os-s3) 20px;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s3) var(--os-s4);
  }
}

.overview-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.overview-checks {
  display: grid;
  gap: var(--os-s2);
}

.overview-owner,
.overview-again {
  margin-top: var(--os-s3);
}

.overview-owner p {
  margin: 0 0 var(--os-s2);
}

.overview-history summary {
  min-height: var(--os-ctl);
  padding: 10px 0;
  font-weight: var(--os-w-medium);
  cursor: pointer;
}
</style>
