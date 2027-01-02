<script setup lang="ts">
// 仅当前用户的可访问案例。每次查看与下载都实时核权，不缓存文件、链接或已读内容。
import type {
  AccessCase,
  AccessResult,
} from '#/api/composables/enterprise-access';

import {
  nextTick,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  shallowRef,
} from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';
import { OsList, OsNotice, OsRow, OsState } from '#/components/os';
import { createBookFence } from '#/store/book-selection';

import { validRows } from '../workbench/state';
import { caseState } from './display';
import { messages } from './messages';

const props = defineProps<{ blocked?: Set<string> }>();
const emit = defineEmits<{
  checked: [count: number, conflict: boolean];
  failed: [];
  loading: [];
  lost: [reason: 'changed' | 'lost', id?: string];
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const fence = createBookFence();
const cases = shallowRef<AccessCase[]>([]);
const text = ref('');
const issue = ref('');
const busy = ref(false);
let active = false;
let returnFocus: HTMLElement | undefined;
let returnScroll = 0;

// 选账、切换窗口和接口失败均须清除上一轮结果。
function reset(error = '') {
  emit('loading');
  returnFocus = undefined;
  fence.invalidate();
  cases.value = [];
  text.value = '';
  issue.value = error;
  busy.value = false;
}

// 列表读取成功只代表本次获权案例，不能恢复此前已拒绝的项目。
function loaded(
  response: Awaited<ReturnType<typeof enterpriseAccess.ListMyAccess>>,
) {
  if (
    !response ||
    typeof response !== 'object' ||
    Array.isArray(response) ||
    !validRows(response.cases, response.total)
  )
    throw new Error('案例数量异常');
  const entries = response.cases ?? [];
  if (
    entries.some(
      (row) =>
        !row?.id ||
        !row.title ||
        (row.download !== undefined && typeof row.download !== 'boolean'),
    )
  )
    throw new Error('案例读取异常');
  cases.value = entries.filter((row) => !props.blocked?.has(row.id!));
  const conflict = cases.value.length !== entries.length;
  if (conflict) console.error('[工作台] 获权列表与单项拒绝矛盾');
  emit('checked', cases.value.length, conflict);
}

// 仅拿服务端本次返回的安全标题，不提前获取明细或文件。
async function load() {
  if (!active || busy.value) return;
  reset();
  const ticket = fence.capture();
  busy.value = true;
  try {
    const response = await enterpriseAccess.ListMyAccess({});
    if (fence.current(ticket)) loaded(response);
  } catch (error) {
    if (fence.current(ticket)) readFailed(error);
  } finally {
    if (fence.current(ticket)) busy.value = false;
  }
}

// 列表拒绝需要父层复核账套，普通读故障只提供重试。
function readFailed(error: unknown) {
  const code = Number((error as { code?: number })?.code);
  const changed = code === 403;
  reset(changed ? 'changed' : 'failed');
  if (changed) emit('lost', 'changed');
  else emit('failed');
}

// 服务端核准后才创建单次本地链接，使用完立即销毁。
function download(response: AccessResult) {
  if (!response.content || !response.filename)
    return void (issue.value = 'fileIssue');
  const data = Uint8Array.from(
    atob(response.content),
    (char) => char.codePointAt(0) ?? 0,
  );
  const file = new Blob([data], { type: 'application/octet-stream' });
  const link = document.createElement('a');
  link.download = response.filename.replaceAll(/[\\/]/gu, '_');
  link.href = URL.createObjectURL(file);
  try {
    link.click();
  } finally {
    URL.revokeObjectURL(link.href);
  }
}

// 单项拒绝只清理当前案例，其他仍获权项由最新列表独立判断。
function reject(entry: AccessCase) {
  text.value = '';
  issue.value = 'lost';
  cases.value = cases.value.filter((item) => item.id !== entry.id);
  returnFocus = undefined;
  emit('lost', 'lost', entry.id);
}

// 只认可实时鉴权与查询审计成功的实际响应。
function display(response: AccessResult, entry: AccessCase) {
  const decision = response.decision;
  const allowed =
    decision?.allowed === true &&
    decision.reason === 'ALLOWED' &&
    typeof decision.auditId === 'string' &&
    Boolean(decision.auditId.trim());
  if (!allowed) return reject(entry);
  if (entry.download) download(response);
  else text.value = response.text ?? '';
}

// 动作失败按状态分流，网络中断不自动重试或生成文件。
function useFailed(error: unknown, entry: AccessCase) {
  const code = Number((error as { code?: number })?.code);
  if ([403, 404, 409].includes(code)) return reject(entry);
  text.value = '';
  issue.value = code === 401 ? 'changed' : 'failed';
  if (code === 401) reset('changed');
}

// 收起正文后恢复同一仍获权列表的位置和触发焦点。
function closeText() {
  text.value = '';
  void nextTick(() => {
    if (returnFocus?.isConnected) {
      returnFocus.focus({ preventScroll: true });
      document.documentElement.scrollTop = returnScroll;
    }
    returnFocus = undefined;
  });
}

// 本人执行请求不传账号、字段、账套或模拟参数。
async function use(entry: AccessCase) {
  if (!active || busy.value || !entry.id || !cases.value.includes(entry))
    return;
  returnFocus = document.activeElement as HTMLElement;
  returnScroll = document.documentElement.scrollTop;
  const ticket = fence.capture();
  busy.value = true;
  text.value = '';
  issue.value = '';
  try {
    const response = await enterpriseAccess.UseAccess({ caseId: entry.id });
    if (fence.current(ticket)) display(response, entry);
  } catch (error) {
    if (fence.current(ticket)) useFailed(error, entry);
  } finally {
    if (fence.current(ticket)) busy.value = false;
  }
}

// 仅在工作台可见时读取，页面缓存或关闭时使迟到响应失效。
function activate() {
  if (active) return;
  active = true;
  void load();
}
function deactivate() {
  active = false;
  reset();
}
function hidden() {
  if (document.hidden) reset();
  else void load();
}
onMounted(() => {
  window.addEventListener('focus', load);
  document.addEventListener('visibilitychange', hidden);
  activate();
});
onActivated(activate);
onDeactivated(deactivate);
onBeforeUnmount(() => {
  deactivate();
  window.removeEventListener('focus', load);
  document.removeEventListener('visibilitychange', hidden);
});
</script>
<template>
  <section
    data-testid="my-access"
    class="my-access mb-4 min-w-0 space-y-3"
    aria-live="polite"
  >
    <header class="flex items-center justify-between gap-2">
      <h3>{{ t('my') }}</h3>
      <Button data-testid="my-access-refresh" :loading="busy" @click="load">
        {{ t('refresh') }}
      </Button>
    </header>
    <!-- 读取失败和文件打不开是出错，事项或权限变化只需要留意。 -->
    <OsNotice
      v-if="issue"
      :kind="['failed', 'fileIssue'].includes(issue) ? 'bad' : 'note'"
      role="alert"
    >
      {{ t(issue) }}
    </OsNotice>
    <OsState v-else-if="busy && cases.length === 0" kind="loading" />
    <OsState v-else-if="cases.length === 0" :title="t('empty')" kind="empty" />
    <OsList v-if="cases.length > 0" :label="t('my')">
      <OsRow v-for="entry in cases" :key="entry.id" data-testid="my-case">
        {{ entry.title }}
        <template #meta>
          <span v-if="entry.day">{{ entry.day }}</span>
          <span v-if="caseState(entry.state, t('hcm.personal.pending'))">
            {{ caseState(entry.state, t('hcm.personal.pending')) }}
          </span>
        </template>
        <template #action>
          <Button
            :aria-label="
              $t(
                entry.download ? 'osAccess.my.fetchOne' : 'osAccess.my.useOne',
                { name: entry.title },
              )
            "
            :data-testid="entry.download ? 'download-case' : 'use-case'"
            :disabled="busy"
            @click="use(entry)"
          >
            {{ t(entry.download ? 'download' : 'use') }}
          </Button>
        </template>
      </OsRow>
    </OsList>
    <template v-if="text">
      <p
        :aria-label="$t('osAccess.my.text')"
        class="case-text"
        data-testid="case-text"
        role="region"
      >
        {{ text }}
      </p>
      <Button size="small" data-testid="case-close" @click="closeText">
        {{ t('close') }}
      </Button>
    </template>
  </section>
</template>
<style scoped>
.my-access {
  padding: var(--os-s4) 20px;
  line-height: var(--os-lh);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s3) var(--os-s4);
  }
}

.my-access h3 {
  margin: 0;
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

/* 看到的原文放在浅底里，和清单分开。 */
.case-text {
  padding: var(--os-s3);
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}
</style>
