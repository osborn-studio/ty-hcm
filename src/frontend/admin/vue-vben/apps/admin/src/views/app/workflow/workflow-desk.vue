<script setup lang="ts">
// 工作台只使用服务端已获权清单、计数和动作。
import type { WorkItem } from '#/api/composables/enterprise-workflow';

import { computed, nextTick, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { messages } from './messages';
import { legacyBusiness } from './requests';
import { useWork } from './use-work';
import WorkDetail from './work-detail.vue';
import WorkEditor from './work-editor.vue';
import WorkRules from './work-rules.vue';

const props = defineProps<{ blocked?: Set<string>; bookId: string }>();
const emit = defineEmits<{
  checked: [pending: string, conflict: boolean];
  failed: [];
  loading: [];
  lost: [reason: 'changed' | 'lost', id?: string];
  zone: [timeZone: string | undefined];
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const {
  desk,
  busy,
  issue,
  tab,
  page,
  detail,
  rules,
  preview,
  pending,
  receipt,
  editing,
  prior,
  reason,
  events,
  key,
  conflict,
  retryRule,
  list,
  reload,
  open,
  closePanel,
  save,
  send,
  check,
  configure,
  publish,
  file,
  trace,
  previous,
} = useWork(props.bookId, (id) => emit('lost', id ? 'lost' : 'changed', id));
const tabs = ['all', 'pending', 'mine', 'handled', 'blocked'] as const;
const expanded = computed(() =>
  Boolean(detail.value || editing.value || rules.value),
);
const restricted = computed(() => busy.value || issue.value === 'unknown');
const rows = computed(() =>
  (desk.value?.items ?? []).filter(
    (row) => row.caseId && !props.blocked?.has(row.caseId),
  ),
);
const canCreate = computed(() =>
  desk.value?.forms?.some((choice) => legacyBusiness(choice.business)),
);
// useWork 已校验账套和请求代次。清单被撤回或切换时同步撤回第二来源。
watch(
  desk,
  (value) =>
    emit('zone', value?.bookId === props.bookId ? value.zone : undefined),
  { flush: 'sync' },
);

// 仅在当前流程读取成功时回传服务端 pending，失败不构成零。
watch(
  () => [desk.value, busy.value, issue.value] as const,
  ([value, pending, problem]) => {
    if (problem) emit('failed');
    if (!value || pending || problem) return emit('loading');
    emit(
      'checked',
      value.pending ?? '0',
      rows.value.length !== (value.items?.length ?? 0),
    );
  },
  { flush: 'sync' },
);

// 草稿编辑使用副本，取消时仍可查看上次服务器原件。
function edit(row?: WorkItem) {
  if (!row) {
    closePanel();
    editing.value = {
      business: '',
      objectId: '',
      organization: undefined,
      evidenceId: '',
      fields: undefined,
      guardVersion: undefined,
      clearLeader: undefined,
    };
    return;
  }
  if (
    legacyBusiness(row.business) &&
    row.actions?.includes('SAVE') &&
    detail.value?.form
  )
    editing.value = structuredClone(detail.value.form);
}
function showAction(action: string) {
  if (action === 'SAVE') edit(detail.value?.item);
  else void check(action);
}
let returnFocus: HTMLElement | undefined;
let returnTarget = '';
let returnScroll = 0;

// 打开详情前保存当前筛选所在位置，详情仍逐次重验。
function openRow(row: Partial<WorkItem>) {
  returnFocus = document.activeElement as HTMLElement;
  returnTarget = returnFocus.dataset.testid ?? '';
  returnScroll = document.documentElement.scrollTop;
  void open(row);
}

// 返回只恢复同一获权列表的触发点和位置，失权清场时不复用。
function close() {
  closePanel();

  void nextTick(() => {
    const target = returnTarget
      ? document.querySelector<HTMLElement>(`[data-testid="${returnTarget}"]`)
      : undefined;
    const focus = target ?? returnFocus;
    if (focus?.isConnected) {
      focus.focus({ preventScroll: true });
      document.documentElement.scrollTop = returnScroll;
    }
    returnFocus = undefined;
    returnTarget = '';
  });
}

function accept() {
  if (preview.value?.proof && !preview.value.missing?.length)
    void send(pending.value);
}
function cancelPreview() {
  preview.value = undefined;
  pending.value = undefined;
}
function retry() {
  if (retryRule.value) void publish(retryRule.value);
  else void send(pending.value);
}
</script>
<template>
  <section
    class="work mb-5 min-w-0 rounded-lg border"
    data-testid="workflow"
    :aria-busy="busy"
  >
    <header class="flex flex-wrap items-center gap-2 border-b p-4">
      <h3 class="mr-auto font-semibold">{{ t('desk') }}</h3>
      <button
        v-if="desk?.canConfigure"
        data-testid="work-rules"
        :disabled="restricted"
        @click="configure"
      >
        {{ t('rules') }}
      </button>
      <button
        v-if="canCreate"
        data-testid="work-new"
        class="primary"
        :disabled="restricted"
        @click="edit()"
      >
        {{ t('new') }}
      </button>
      <button data-testid="work-refresh" :disabled="busy" @click="reload">
        {{ t('refresh') }}
      </button>
    </header>
    <div
      v-if="receipt"
      data-testid="work-result"
      role="status"
      class="bg-primary/5 text-primary px-4 py-3"
    >
      {{ t('done') }} #{{ receipt.caseId }} · {{ t('version') }}
      {{ receipt.revision }} · {{ t(receipt.state || 'saved') }}
      <span v-if="receipt.execution"> / {{ t(receipt.execution) }}</span>
      <span v-if="receipt.acceptNo">
        · {{ t('accept') }} {{ receipt.acceptNo }}
      </span>
      <span v-if="receipt.issue"> · {{ t(receipt.issue) }}</span>
    </div>
    <div v-if="issue" role="alert" class="space-x-2 px-4 py-3 text-amber-700">
      <span>
        {{ t(issue) }}
      </span>
      <template v-if="issue === 'unknown'">
        <code>{{ retryRule?.requestKey || pending?.requestKey }}</code>
        <button data-testid="work-retry" @click="retry">
          {{ t('retry') }}
        </button>
      </template>
    </div>
    <div v-if="desk" class="p-4">
      <div v-if="expanded">
        <div class="mb-4 flex items-center justify-between gap-2">
          <button
            data-testid="work-close"
            :disabled="restricted"
            @click="close"
          >
            {{ t('back') }}
          </button>
          <span class="text-muted-foreground text-xs">
            {{ desk.zone }}
          </span>
        </div>
        <fieldset :disabled="restricted" class="min-w-0">
          <WorkRules
            v-if="rules"
            :key="rules.guard"
            :rules="rules"
            @publish="publish"
          />
          <WorkEditor
            v-else-if="editing"
            v-model="editing"
            :desk="desk"
            :conflict="conflict"
            :existing="Boolean(detail)"
            @save="save"
            @cancel="editing = undefined"
            @latest="open($event)"
          />
          <WorkDetail
            v-else-if="detail"
            v-model:reason="reason"
            v-model:query="key"
            :detail="detail"
            :events="events"
            :prior="prior"
            :preview="preview"
            :pending="pending"
            @cancel="cancelPreview"
            @confirm="accept"
            @file="file"
            @trace="trace"
            @open="open"
            @compare="previous"
            @act="showAction"
          />
        </fieldset>
      </div>
      <template v-else>
        <nav class="mb-3 flex flex-wrap gap-2">
          <button
            v-for="k in tabs"
            :key="k"
            :data-testid="`work-tab-${k}`"
            :aria-pressed="tab === k"
            :disabled="busy"
            @click="list(k)"
          >
            {{ t(k) }}
            <span
              v-if="k !== 'all'"
              :data-testid="k === 'pending' ? 'workflow-pending' : undefined"
            >
              {{ desk[k] || '0' }}
            </span>
          </button>
        </nav>
        <div class="overflow-auto">
          <table
            v-if="rows.length > 0"
            class="w-full whitespace-nowrap text-left"
          >
            <thead>
              <tr>
                <th>{{ t('subject') }}</th>
                <th>{{ t('effective') }}</th>
                <th>{{ t('state') }}</th>
                <th>{{ t('execution') }}</th>
                <th>{{ t('version') }}</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in rows" :key="row.caseId" class="border-b">
                <td>
                  <strong>
                    {{ row.title }}
                  </strong>
                  <div class="text-muted-foreground text-xs">
                    {{ t(row.business || 'business') }} · #{{ row.caseId }}
                  </div>
                </td>
                <td>{{ row.effectiveOn || '—' }}</td>
                <td>
                  {{ t(row.state || 'state') }}
                  <div v-if="row.issue" class="text-xs text-amber-700">
                    {{ t(row.issue) }}
                  </div>
                </td>
                <td>{{ row.execution ? t(row.execution) : '—' }}</td>
                <td>{{ row.revision }}</td>
                <td>
                  <button
                    :data-testid="`work-open-${row.caseId}`"
                    :disabled="busy"
                    @click="openRow(row)"
                  >
                    {{ t('more') }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
          <p v-else class="text-muted-foreground py-6 text-center">
            {{ t('empty') }}
          </p>
        </div>
        <footer
          v-if="Number(desk.total) > 10"
          class="mt-3 flex items-center justify-end gap-2"
        >
          {{ desk.total }} {{ t('of') }}
          <button :disabled="page <= 1 || busy" @click="list(tab, page - 1)">
            {{ t('previous') }}
          </button>
          {{ page }}
          <button
            :disabled="page * 10 >= Number(desk.total) || busy"
            @click="list(tab, page + 1)"
          >
            {{ t('next') }}
          </button>
        </footer>
      </template>
    </div>
  </section>
</template>
<style scoped>
.work :deep(button) {
  padding: 6px 12px;
  font-size: 13px;
  line-height: 20px;
  color: inherit;
  background: transparent;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.work :deep(button:enabled:hover),
.work :deep(button[aria-pressed='true']) {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 8%);
  border-color: currentcolor;
}

.work :deep(button.primary:enabled) {
  color: hsl(var(--primary-foreground));
  background: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.work :deep(button:disabled) {
  cursor: not-allowed;
  opacity: 0.5;
}

.work :deep(th),
.work :deep(td) {
  padding: 10px 12px;
  vertical-align: middle;
}

.work :deep(th) {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  background: hsl(var(--muted) / 65%);
}

.work :deep(input:not([type='checkbox'])),
.work :deep(select),
.work :deep(textarea) {
  width: 100%;
  min-height: 36px;
  padding: 6px 9px;
  color: inherit;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.work :deep(label) {
  display: grid;
  gap: 5px;
  min-width: 0;
  font-size: 13px;
}

.work :deep(dd) {
  margin-top: 4px;
  overflow-wrap: anywhere;
}

.work :deep(dt) {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}
</style>
