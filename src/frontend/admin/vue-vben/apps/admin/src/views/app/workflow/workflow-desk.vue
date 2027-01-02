<script setup lang="ts">
// 流程待办：清单、原单、编辑和规则都在这一块里，只用服务端已获权的清单、计数和动作。
import type { WorkItem } from '#/api/composables/enterprise-workflow';

import { computed, nextTick, onActivated, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsCard, OsNotice, OsState } from '#/components/os';
import { takeCase } from '#/stores/linked-case';

import { zoneLabel } from '../presentation';
import { decimal } from '../workbench/state';
import { messages } from './messages';
import { legacyBusiness } from './requests';
import { useWork } from './use-work';
import WorkDetail from './work-detail.vue';
import WorkEditor from './work-editor.vue';
import WorkList from './work-list.vue';
import WorkRules from './work-rules.vue';
import WorkTabs from './work-tabs.vue';

const props = defineProps<{ blocked?: Set<string>; bookId: string }>();
const emit = defineEmits<{
  checked: [pending: string, conflict: boolean];
  failed: [];
  loading: [];
  lost: [reason: 'changed' | 'lost', id?: string];
  zone: [timeZone: string | undefined];
}>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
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
const keys = ['all', 'pending', 'mine', 'handled', 'blocked'] as const;
// 服务端省略的数量就是零，全部可见不写数量。
const tabs = computed(() =>
  keys.map((name) => ({
    count: name === 'all' ? undefined : desk.value?.[name] || '0',
    key: name,
    label: t(name),
  })),
);
// 时区写名称，不写技术码。
const zoneName = computed(() =>
  zoneLabel(desk.value?.zone ?? '', locale?.value ?? 'zh-CN'),
);
const expanded = computed(() =>
  Boolean(detail.value || editing.value || rules.value),
);
// 打开原单后清单消失，键盘焦点移到返回按钮，不掉回页面开头。
const panel = ref<HTMLElement>();
watch(expanded, async (open) => {
  await nextTick();
  if (!open || document.activeElement !== document.body) return;
  panel.value?.querySelector('button')?.focus({ preventScroll: true });
});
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

// 从链接进来时带的单据，清单读到以后打开一次。能不能看仍由服务器核对。
let linked = takeCase('org');
onActivated(() => {
  linked = takeCase('org') ?? linked;
});
watch(
  () => Boolean(desk.value) && !busy.value && !issue.value,
  (ready) => {
    if (!ready || !linked) return;
    const caseId = linked;
    linked = undefined;
    if (decimal(caseId)) openRow({ caseId });
  },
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

// 办理结果写成一句：原单号、修订、状态，后面是受理号和问题。
const outcome = computed(() => {
  const { acceptNo, caseId, execution, issue, revision, state } =
    receipt.value ?? {};
  return [
    `${t('done')} #${caseId}`,
    `${t('version')} ${revision}`,
    [t(state || 'saved'), execution && t(execution)]
      .filter(Boolean)
      .join(' / '),
    acceptNo && `${t('accept')} ${acceptNo}`,
    issue && t(issue),
  ]
    .filter(Boolean)
    .join(' · ');
});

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
  <OsCard
    :aria-busy="busy"
    class="work"
    data-testid="workflow"
    :title="t('desk')"
  >
    <template #extra>
      <div class="work-buttons">
        <Button
          v-if="desk?.canConfigure"
          data-testid="work-rules"
          :disabled="restricted"
          @click="configure"
        >
          {{ t('rules') }}
        </Button>
        <Button
          v-if="canCreate"
          data-testid="work-new"
          :disabled="restricted"
          :type="expanded ? 'default' : 'primary'"
          @click="edit()"
        >
          {{ t('new') }}
        </Button>
        <Button data-testid="work-refresh" :disabled="busy" @click="reload">
          {{ t('refresh') }}
        </Button>
      </div>
    </template>
    <div class="work-body">
      <OsNotice
        v-if="receipt"
        data-testid="work-result"
        :kind="receipt.issue ? 'bad' : 'good'"
        role="status"
      >
        {{ outcome }}
      </OsNotice>
      <!-- 结果没查清时只能按原请求号核对，不能重新办。 -->
      <OsNotice v-if="issue" kind="bad">
        {{ t(issue) }}
        <code v-if="issue === 'unknown'">
          {{ retryRule?.requestKey || pending?.requestKey }}
        </code>
        <template v-if="issue === 'unknown'" #action>
          <Button data-testid="work-retry" @click="retry">
            {{ t('retry') }}
          </Button>
        </template>
      </OsNotice>
      <OsState v-if="busy && !desk" kind="loading" />
      <div v-if="desk && expanded" ref="panel" class="work-body">
        <div class="work-head">
          <Button
            data-testid="work-close"
            :disabled="restricted"
            @click="close"
          >
            {{ t('back') }}
          </Button>
          <span class="work-note">{{ zoneName }}</span>
        </div>
        <fieldset :disabled="restricted">
          <WorkRules
            v-if="rules"
            :key="rules.guard"
            :rules="rules"
            @publish="publish"
          />
          <WorkEditor
            v-else-if="editing"
            v-model="editing"
            :conflict="conflict"
            :desk="desk"
            :existing="Boolean(detail)"
            @cancel="editing = undefined"
            @latest="open($event)"
            @save="save"
          />
          <WorkDetail
            v-else-if="detail"
            v-model:query="key"
            v-model:reason="reason"
            :detail="detail"
            :events="events"
            :pending="pending"
            :preview="preview"
            :prior="prior"
            @act="showAction"
            @cancel="cancelPreview"
            @compare="previous"
            @confirm="accept"
            @file="file"
            @open="open"
            @trace="trace"
          />
        </fieldset>
      </div>
      <template v-else-if="desk">
        <WorkTabs
          :active="tab"
          :disabled="busy"
          :label="t('desk')"
          :options="tabs"
          @choose="list($event)"
        />
        <WorkList
          :busy="busy"
          :page="page"
          :rows="rows"
          :total="Number(desk.total)"
          @open="openRow"
          @turn="list(tab, $event)"
        />
      </template>
    </div>
  </OsCard>
</template>
<style scoped>
.work-body {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  min-width: 0;
}

/* 分段按钮按内容宽，不撑满。 */
.work-body > .work-tabs {
  align-self: flex-start;
}

.work-body fieldset {
  min-width: 0;
  padding: 0;
  margin: 0;
  border: 0;
}

.work-head {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  justify-content: space-between;
}

/* 下面几类由清单、原单、编辑和规则共用。 */
.work :deep(.work-buttons) {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.work :deep(.work-form),
.work :deep(.work-part) {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
}

.work :deep(.work-note) {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.work :deep(h3),
.work :deep(h4) {
  margin: 0;
  font-weight: var(--os-w-bold);
  overflow-wrap: anywhere;
}

.work :deep(.work-grid) {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: var(--os-s3) var(--os-s4);
}

.work :deep(.work-wide) {
  grid-column: 1 / -1;
}

.work :deep(label) {
  display: grid;
  gap: var(--os-s1);
  min-width: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 原生输入框与其他页面同高，手机上字号够大不会自动放大。 */
.work :deep(input),
.work :deep(select),
.work :deep(textarea) {
  width: 100%;
  min-width: 0;
  min-height: var(--os-ctl-s);
  padding: 6px var(--os-s3);
  font-size: var(--os-t-md);
  color: var(--os-ink);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  @media (width <= 760px) {
    font-size: 16px;
  }
}

.work :deep(input:read-only),
.work :deep(select:disabled) {
  color: var(--os-ink-2);
  background: var(--os-sunken);
}
</style>
