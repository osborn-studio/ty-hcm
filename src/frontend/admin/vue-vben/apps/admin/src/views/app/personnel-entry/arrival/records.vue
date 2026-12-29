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

import EntryFields from '../entry-fields.vue';
import { conflicting, unresolved } from './arrival';
import { field, t } from './display';
import { invalid } from './guard';
import { lockRange, needsCorrection } from './issues';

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
const range = computed(() => lockRange(detail.value.lockBasis));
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
const records = computed(() =>
  facts.value
    .map((fact) => ({
      at: deskTime(fact.recordedAt, detail.value.zone),
      actor: fact.actorName,
      opinion: text(fact),
    }))
    .filter((item) => item.opinion),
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
  <section class="my-3 grid gap-3">
    <a-alert
      v-if="detail.takeoverRequired"
      type="warning"
      show-icon
      :message="t('takeover')"
    />
    <a-alert
      v-if="needsCorrection(facts)"
      type="warning"
      show-icon
      :message="t('correct')"
    />
    <a-alert
      v-else-if="unresolved(detail)"
      type="warning"
      show-icon
      :message="t('pending')"
    />
    <a-alert
      v-if="conflicting(detail)"
      type="warning"
      show-icon
      :message="t('inconsistent')"
    />
    <template v-if="range || detail.issue === 'PER_PERIOD_LOCK'">
      <a-alert type="warning" show-icon :message="t('lockedDetails')" />
      <p v-if="range">{{ t('periods') }} {{ range }}</p>
    </template>
    <!-- 本人或经办已提交的原说明仅按原单获权文本显示。 -->
    <p v-if="last">{{ t('notices') }} {{ last }}</p>
    <PersonnelHistory :title="t('details')" :rows="records" />
    <div v-for="item in pending" :key="item.id" class="bg-muted rounded p-3">
      <p class="mb-2 whitespace-pre-wrap">{{ text(item) }}</p>
      <a-button
        v-for="yes in [false, true]"
        :key="String(yes)"
        class="mr-2"
        :disabled="guard.busy.value"
        @click="review(item, yes)"
      >
        {{ decision(item, yes) }}
      </a-button>
    </div>
    <!-- 经办收到的消息单独登记。 -->
    <details v-if="detail.actions?.includes('MESSAGE')">
      <summary class="cursor-pointer">{{ t('message') }}</summary>
      <p class="my-3">{{ t('messageHelp') }}</p>
      <EntryFields
        ref="fields"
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
