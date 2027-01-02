<script setup lang="ts">
// 原单、旧版、实际审批路线和执行证据分块显示。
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

import { Button } from 'ant-design-vue';

import { OsChange, OsNotice } from '#/components/os';

import { messages } from './messages';
import { changeRows, fact, timeText } from './presentation';
import { legacyBusiness } from './requests';
import WideFacts from './tickets/wide-facts.vue';
import PreviewPanel from './work-preview.vue';
import TracePanel from './work-trace.vue';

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
const say = (key: string) => t(key); // 展示函数只需要按键取词
const diff = computed(() => changeRows(say, props.prior, props.detail.form));
const options = computed(() =>
  (item.value?.actions ?? []).filter(
    (action) => action !== 'SAVE' || legacyBusiness(item.value?.business),
  ),
);
// 一次只突出一个主要动作，其余用普通按钮。
const main = computed(() =>
  options.value.find((a) => ['APPROVE', 'DISPATCH', 'SUBMIT'].includes(a)),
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

// 每张原单都有的项目，没有值时写清楚。
const basics = computed(() => {
  const { business, effectiveOn, execution, state } = item.value ?? {};
  const parent = org.value?.parentId && `#${org.value.parentId}`;
  const type = [t(business || 'business'), org.value?.code];
  return [
    fact(say, 'business', type.filter(Boolean).join(' · ')),
    fact(say, 'effective', effectiveOn),
    fact(say, 'state', state && t(state)),
    fact(say, 'execution', execution && t(execution)),
    fact(say, 'parent', [parent, org.value?.brand].filter(Boolean).join(' · ')),
    fact(say, 'kind', org.value?.kind && t(org.value.kind)),
    fact(say, 'reason', org.value?.reason),
    fact(say, 'reviewers', props.detail.reviewers?.join(' → ')),
  ];
});

// 只有这类单据才有的项目，没返回就不列。
const extras = computed(() => {
  const merge = org.value?.mergeId && `#${org.value.mergeId}`;
  const leader = showLeader.value && leaderLabel.value;
  const rows: [string, 0 | false | string | undefined][] = [
    ['merge', merge],
    ['leader', leader],
    ['accept', item.value?.acceptNo],
    ['instruction', props.detail.instruction],
    ['receipt', props.detail.receipt],
    ['resultRef', item.value?.resultRef],
  ];
  return rows.flatMap(([key, value]) => (value ? fact(say, key, value) : []));
});
</script>
<template>
  <article v-if="item" class="work-detail" data-testid="work-detail">
    <div>
      <h3>{{ item.title }} · #{{ item.caseId }}</h3>
      <p class="work-note">
        {{ t('version') }} {{ item.revision }} ·
        {{ timeText(say, item.updatedAt, locale) }}
      </p>
    </div>
    <OsNotice v-if="item.issue" kind="bad">{{ t(item.issue) }}</OsNotice>
    <WideFacts :rows="[...basics, ...extras]" />
    <p v-if="item.reason">{{ t('opinion') }} · {{ item.reason }}</p>
    <div v-if="detail.canDownload">
      <Button data-testid="work-file" @click="emit('file')">
        {{ t('file') }}
      </Button>
    </div>
    <PreviewPanel
      v-if="preview"
      :pending="pending"
      :preview="preview"
      @cancel="emit('cancel')"
      @confirm="emit('confirm')"
    />
    <section v-else-if="options.length > 0" class="work-part">
      <p class="work-note">{{ t('note') }}</p>
      <label v-if="needsReason">
        <span>{{ t('opinion') }}</span>
        <input v-model="reason" data-testid="work-reason" maxlength="500" />
      </label>
      <div class="work-buttons">
        <Button
          v-for="a in options"
          :key="a"
          :data-testid="`work-${a}`"
          :type="a === main ? 'primary' : 'default'"
          @click="emit('act', a)"
        >
          {{ t(a === 'SAVE' ? 'edit' : a) }}
        </Button>
      </div>
    </section>
    <!-- 历史修订可以打开看，也可以和现在这一版对照。 -->
    <section v-if="(detail.history?.length ?? 0) > 1" class="work-part">
      <h4>{{ t('history') }}</h4>
      <div class="work-buttons">
        <template v-for="h in detail.history" :key="h.revision">
          <Button
            :aria-pressed="h.revision === item.revision"
            @click="emit('open', h)"
          >
            #{{ h.revision }} · {{ t(h.state || 'state') }}
          </Button>
          <Button
            v-if="Number(h.revision) + 1 === item.revision"
            @click="emit('compare', h)"
          >
            {{ t('compare') }}
          </Button>
        </template>
      </div>
    </section>
    <OsChange v-if="diff.length > 0" :rows="diff" />
    <TracePanel
      v-if="detail.canAudit"
      v-model:query="query"
      :events="events"
      @trace="emit('trace')"
    />
  </article>
</template>
<style scoped>
.work-detail {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}
</style>
