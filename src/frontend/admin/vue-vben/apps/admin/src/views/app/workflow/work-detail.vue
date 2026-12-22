<script setup lang="ts">
// 原单、旧版、实际审批路线和执行证据分栏显示。
import type {
  WorkAction,
  WorkDetail,
  WorkForm,
  WorkItem,
  WorkPreview,
  WorkTrace,
} from '#/api/composables/enterprise-workflow';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { timeLabel } from '../access/direct';
import { messages } from './messages';
import { differences, legacyBusiness } from './requests';

const props = defineProps<{
  detail: WorkDetail;
  events?: WorkTrace[];
  pending?: WorkAction;
  preview?: WorkPreview;
  prior?: WorkForm;
}>();
const emit = defineEmits<{
  act: [string];
  cancel: [];
  compare: [WorkItem];
  confirm: [];
  file: [];
  open: [WorkItem];
  trace: [];
}>();
const reason = defineModel<string>('reason', { required: true });
const query = defineModel<string>('query', { required: true });
const { t, locale } = useI18n({ messages, useScope: 'local' });
const item = computed(() => props.detail.item);
const org = computed(() => props.detail.form?.organization);
const diff = computed(() => differences(props.prior, props.detail.form));
const options = computed(() =>
  (item.value?.actions ?? []).filter(
    (action) => action !== 'SAVE' || legacyBusiness(item.value?.business),
  ),
);
const needsReason = computed(() =>
  options.value.some((a) =>
    ['EXCEPTION_RETURN', 'RETURN', 'TERMINATE'].includes(a),
  ),
);
const showLeader = computed(
  () =>
    !!org.value?.leaderId ||
    !!props.detail.form?.clearLeader ||
    !!props.detail.form?.fields?.includes('leaderId'),
);
const leaderLabel = computed(() =>
  props.detail.form?.clearLeader ? t('leaderCleared') : t('leaderUnreadable'),
);

// 负责人差异仅展示可读状态，不能用人员编号冒充姓名。
function differenceText(
  row: ReturnType<typeof differences>[number],
  side: 'after' | 'before',
) {
  if (row.key !== 'leader') return row[side] || '—';
  const form = side === 'before' ? props.prior : props.detail.form;
  if (form?.clearLeader) return t('leaderCleared');
  return row[side] ? t('leaderUnreadable') : '—';
}
</script>
<template>
  <article v-if="item" class="space-y-4" data-testid="work-detail">
    <header class="flex flex-wrap items-center gap-2">
      <h3 class="mr-auto text-base font-semibold">
        {{ item.title }} · #{{ item.caseId }}
      </h3>
      <span>
        {{ t('version') }} {{ item.revision }} ·
        {{ timeLabel(item.updatedAt, locale) }}
      </span>
    </header>
    <dl class="grid grid-cols-2 gap-4 rounded-lg border p-4 md:grid-cols-4">
      <div>
        <dt>{{ t('business') }}</dt>
        <dd>{{ t(item.business || 'business') }} · {{ org?.code }}</dd>
      </div>
      <div>
        <dt>{{ t('effective') }}</dt>
        <dd>{{ item.effectiveOn || '—' }}</dd>
      </div>
      <div>
        <dt>{{ t('state') }}</dt>
        <dd>{{ t(item.state || 'state') }}</dd>
      </div>
      <div>
        <dt>{{ t('execution') }}</dt>
        <dd>{{ item.execution ? t(item.execution) : '—' }}</dd>
      </div>
      <div>
        <dt>{{ t('parent') }}</dt>
        <dd>#{{ org?.parentId }} · {{ org?.brand || '—' }}</dd>
      </div>
      <div>
        <dt>{{ t('kind') }}</dt>
        <dd>{{ t(org?.kind || 'kind') }}</dd>
      </div>
      <div v-if="org?.mergeId">
        <dt>{{ t('merge') }}</dt>
        <dd>#{{ org.mergeId }}</dd>
      </div>
      <div v-if="showLeader">
        <dt>{{ t('leader') }}</dt>
        <dd>{{ leaderLabel }}</dd>
      </div>
      <div>
        <dt>{{ t('reason') }}</dt>
        <dd>{{ org?.reason || '—' }}</dd>
      </div>
      <div>
        <dt>{{ t('reviewers') }}</dt>
        <dd>{{ detail.reviewers?.join(' → ') || '—' }}</dd>
      </div>
      <div v-if="item.acceptNo">
        <dt>{{ t('accept') }}</dt>
        <dd>{{ item.acceptNo }}</dd>
      </div>
      <div v-if="detail.instruction">
        <dt>{{ t('instruction') }}</dt>
        <dd>{{ detail.instruction }}</dd>
      </div>
      <div v-if="detail.receipt">
        <dt>{{ t('receipt') }}</dt>
        <dd>{{ detail.receipt }}</dd>
      </div>
      <div v-if="item.resultRef">
        <dt>{{ t('resultRef') }}</dt>
        <dd>{{ item.resultRef }}</dd>
      </div>
    </dl>
    <p v-if="item.issue" class="text-amber-700">{{ t(item.issue) }}</p>
    <p v-if="item.reason">{{ t('opinion') }} · {{ item.reason }}</p>
    <button
      v-if="detail.canDownload"
      data-testid="work-file"
      @click="emit('file')"
    >
      {{ t('file') }}
    </button>
    <section
      v-if="preview"
      class="bg-primary/5 space-y-3 rounded-lg border p-4"
      data-testid="work-preview"
    >
      <strong>
        {{ t('preview') }} · {{ t(pending?.action || 'confirm') }} ·
        {{ preview.target }}
      </strong>
      <p v-if="preview.ruleId && preview.ruleId !== '0'">
        {{ t('rule') }} #{{ preview.ruleId }} ·
        {{ preview.reviewers?.join(' → ') }}
      </p>
      <p v-if="preview.issue" class="text-amber-700">{{ t(preview.issue) }}</p>
      <p v-if="preview.missing?.length" class="text-amber-700">
        {{ t('missing') }} · {{ preview.missing.join('、') }}
      </p>
      <p v-if="pending?.reason">{{ pending.reason }}</p>
      <p class="text-muted-foreground text-xs">
        {{ t('key') }} {{ pending?.requestKey }}
      </p>
      <div class="flex gap-2">
        <button
          class="primary"
          :disabled="!preview.proof || !!preview.missing?.length"
          data-testid="work-confirm"
          @click="emit('confirm')"
        >
          {{ t('confirm') }}
        </button>
        <button @click="emit('cancel')">{{ t('cancel') }}</button>
      </div>
    </section>
    <section v-else-if="options.length > 0" class="space-y-3">
      <p class="text-muted-foreground text-xs">{{ t('note') }}</p>
      <label v-if="needsReason">
        <span>
          {{ t('opinion') }}
        </span>
        <input v-model="reason" maxlength="500" data-testid="work-reason" />
      </label>
      <div class="flex flex-wrap gap-2">
        <button
          v-for="a in options"
          :key="a"
          :class="{ primary: ['SUBMIT', 'APPROVE', 'DISPATCH'].includes(a) }"
          :data-testid="`work-${a}`"
          @click="emit('act', a)"
        >
          {{ t(a === 'SAVE' ? 'edit' : a) }}
        </button>
      </div>
    </section>
    <div
      v-if="(detail.history?.length ?? 0) > 1"
      class="flex flex-wrap items-center gap-2 border-t pt-3"
    >
      {{ t('history')
      }}<template v-for="h in detail.history" :key="h.revision">
        <button
          :aria-pressed="h.revision === item.revision"
          @click="emit('open', h)"
        >
          #{{ h.revision }} · {{ t(h.state || 'state') }}
        </button>
        <button
          v-if="Number(h.revision) + 1 === item.revision"
          @click="emit('compare', h)"
        >
          {{ t('compare') }}
        </button>
      </template>
    </div>
    <p v-for="d in diff" :key="d.key">
      {{ t(d.key) }} · {{ differenceText(d, 'before') }} →
      {{ differenceText(d, 'after') }}
    </p>
    <section v-if="detail.canAudit" class="space-y-3 border-t pt-3">
      <strong>
        {{ t('trace') }}
      </strong>
      <div class="flex gap-2">
        <input
          v-model="query"
          :placeholder="t('key')"
          :aria-label="t('key')"
        /><button
          class="shrink-0"
          data-testid="work-events"
          @click="emit('trace')"
        >
          {{ t('query') }}
        </button>
      </div>
      <p v-if="events?.length === 0">{{ t('empty') }}</p>
      <div v-for="e in events" :key="e.id" class="border-b py-2">
        <span>
          {{ timeLabel(e.at, locale) }} ·
          {{ t(e.action?.replace(/^WF_/u, '') || 'event') }} ·
          {{ t(e.outcome || 'result') }} · {{ e.actor }}
        </span>
        <div class="text-muted-foreground break-all text-xs">
          {{ e.requestKey }} · {{ e.traceId }} · {{ e.previousVersion || 0 }} →
          {{ e.version || 0 }}
        </div>
      </div>
    </section>
  </article>
</template>
