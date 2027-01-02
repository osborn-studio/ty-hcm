<script setup lang="ts">
// 经办核实区按原记录逐项办理，保留已核记录和报到日期。
import type { Fact } from './arrival';
import type { useIssues } from './issues';
import type { Flow } from './workflow';

import { computed, nextTick, ref } from 'vue';

import { notification } from 'ant-design-vue';

import { deskTime } from '#/views/app/personnel/approval/desk';
import {
  PersonnelHistory,
  PersonnelReason,
} from '#/views/app/personnel/shared';

import OsNotice from '../../../../components/os/os-notice.vue';
import EntryFields from '../entry-fields.vue';
import { conflicting, unresolved } from './arrival';
import { field, t } from './display';
import { invalid } from './guard';
import { lockSpans, lockText, needsCorrection } from './issues';

const props = defineProps<{
  flow: Flow;
  issues: ReturnType<typeof useIssues>;
}>();
const emit = defineEmits<{ changed: [] }>();
const { detail, guard } = props.flow;
const { pending, changed } = props.issues;
const selected = ref<Fact>(); // 原消息或异议
const verdict = ref<'INVALID' | 'VERIFY'>('INVALID'); // 原陈述是否属实
const reason = ref<InstanceType<typeof PersonnelReason>>(); // 复核说明
const fields = ref<InstanceType<typeof EntryFields>>(); // 消息表单
const form = ref({ reportedDay: '', source: '' });
const schema = [field('reportedDay', 'DatePicker'), field('source', 'Input')];
const facts = computed(() => detail.value.facts ?? []);
// 受阻时列明锁了哪几天，没有锁时不显示。
const range = computed(() =>
  lockSpans(detail.value.lockBasis)
    .map((span) => lockText(span))
    .join('、'),
);
// 需要先处理的事项，原经办失效排最前。
const warnings = computed(() => {
  const locked = !!range.value || detail.value.issue === 'PER_PERIOD_LOCK';
  const correct = needsCorrection(facts.value);
  return [
    detail.value.takeoverRequired ? t('takeover') : '',
    correct ? t('correct') : '',
    !correct && unresolved(detail.value) ? t('pending') : '',
    conflicting(detail.value) ? t('inconsistent') : '',
    locked ? t('lockedDetails') : '',
  ].filter(Boolean);
});
const last = computed(() => deskTime(changed.value[0], detail.value.zone));

// 只输出可识别的业务事实和获准回读的经办说明。
function text(fact: Fact) {
  const kind = fact.kind ?? '';
  const known = [
    'REPORT',
    'INSPECT',
    'MISMATCH',
    'OBJECTION',
    'MESSAGE',
    'VERIFY',
    'INVALID',
  ];
  return [
    known.includes(kind) ? t(kind) : '',
    fact.actualDay || fact.reportedDay,
    fact.reason,
  ]
    .filter(Boolean)
    .join(' ');
}
// 没有可读内容的记录不显示。
const records = computed(() =>
  facts.value
    .map((fact) => ({
      at: deskTime(fact.recordedAt, detail.value.zone),
      actor: fact.actorName,
      opinion: text(fact),
    }))
    .filter((item) => item.opinion),
);
// 后端允许登记消息时才给出表单。
const messaging = computed(() => detail.value.actions?.includes('MESSAGE'));
// 没有提醒、记录和可办事项时不占空行。
const shown = computed(
  () =>
    warnings.value.length > 0 ||
    records.value.length > 0 ||
    pending.value.length > 0 ||
    !!last.value ||
    messaging.value,
);

// 明确属实的是报到消息还是资料不符。
function decision(fact: Fact, yes: boolean) {
  if (fact.kind === 'MESSAGE') return t(yes ? 'verified' : 'invalid');
  return t(yes ? 'modify' : 'unchanged');
}

// 每条说明只绑定新选择的原事实。
async function review(fact: Fact, yes: boolean) {
  selected.value = fact;
  verdict.value = yes ? 'VERIFY' : 'INVALID';
  await nextTick();
  reason.value?.open();
}

// 已知失败时保留复核原因。
async function resolve(note: string) {
  if (!selected.value) invalid();
  await props.issues.resolve(selected.value, verdict.value, note);
  if (guard.error.value) invalid();
  emit('changed');
  notification.success({ message: t('saved') });
}

// 只写来源和消息日期，绝不当作实际日。
async function message() {
  const validation = await fields.value?.validate();
  if (!validation?.valid) return;
  await props.issues.message(form.value.reportedDay, form.value.source);
  if (guard.error.value) return;
  emit('changed');
  form.value = { reportedDay: '', source: '' };
  notification.success({ message: t('saved') });
}
</script>

<template>
  <section v-if="shown" class="records">
    <OsNotice v-for="warning in warnings" :key="warning" kind="warn">
      {{ warning }}
    </OsNotice>
    <p v-if="range">{{ t('lockDates') }} {{ range }}</p>
    <!-- 本人或经办已提交的原说明仅按原单获权文本显示。 -->
    <p v-if="last">{{ t('notices') }} {{ last }}</p>
    <PersonnelHistory :title="t('details')" :rows="records" />
    <div v-for="item in pending" :key="item.id" class="records-item">
      <p>{{ text(item) }}</p>
      <div class="records-buttons">
        <a-button
          v-for="yes in [false, true]"
          :key="String(yes)"
          :disabled="guard.busy.value"
          @click="review(item, yes)"
        >
          {{ decision(item, yes) }}
        </a-button>
      </div>
    </div>
    <!-- 经办收到的消息单独登记。 -->
    <details v-if="messaging" class="records-message">
      <summary>{{ t('message') }}</summary>
      <p>{{ t('messageHelp') }}</p>
      <EntryFields
        ref="fields"
        single-column
        :schema="schema"
        :values="form"
        @change="Object.assign(form, $event)"
      />
      <a-button :disabled="guard.busy.value" @click="message">
        {{ t('message') }}
      </a-button>
    </details>
  </section>
  <PersonnelReason
    v-if="selected"
    :key="selected.id + verdict"
    ref="reason"
    :title="decision(selected, verdict === 'VERIFY')"
    :label="t('resolve')"
    :save="resolve"
    :consequence="
      t(
        selected.kind !== 'MESSAGE' && verdict === 'VERIFY'
          ? 'modifyHint'
          : 'resolveHint',
      )
    "
  />
</template>

<style scoped>
.records {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s3);
}

.records p {
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

/* 每条待核事实和它的两个结论放在一起。 */
.records-item {
  display: grid;
  gap: var(--os-s2);
  padding: var(--os-s3);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

.records-buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.records-buttons > * {
  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}

.records-message summary {
  min-height: var(--os-ctl);
  padding: 10px 0;
  font-weight: var(--os-w-medium);
  cursor: pointer;
}

.records-message p {
  margin-bottom: var(--os-s3);
  color: var(--os-ink-2);
}
</style>
