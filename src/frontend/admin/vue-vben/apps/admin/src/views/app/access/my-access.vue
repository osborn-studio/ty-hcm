<script setup lang="ts">
// 仅当前用户的可访问案例。每次查看与下载都实时核权，不缓存文件、链接或已读内容。
import type {
  AccessCase,
  AccessResult,
} from '#/api/composables/enterprise-access';

import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  shallowRef,
} from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';
import { createBookFence } from '#/store/book-selection';

import { messages } from './messages';

const emit = defineEmits<{ lost: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
const fence = createBookFence();
const cases = shallowRef<AccessCase[]>([]);
const text = ref('');
const issue = ref('');
const busy = ref(false);
let active = false;

// 选账、切换窗口和接口失败均须清除上一轮结果。
function reset(error = '') {
  fence.invalidate();
  cases.value = [];
  text.value = '';
  issue.value = error;
  busy.value = false;
}

// 仅拿服务端本次返回的安全标题，不提前获取明细或文件。
async function load() {
  if (!active) return;
  reset();
  const ticket = fence.capture();
  busy.value = true;
  try {
    const response = await enterpriseAccess.ListMyAccess({});
    if (fence.current(ticket))
      cases.value = response.cases?.filter((entry) => !!entry.id) ?? [];
  } catch {
    if (fence.current(ticket)) reset('failed');
  } finally {
    if (fence.current(ticket)) busy.value = false;
  }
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

// 只认可实时鉴权与查询审计成功的实际响应。
function display(response: AccessResult, entry: AccessCase) {
  const decision = response.decision;
  if (
    !decision?.allowed ||
    decision.reason !== 'ALLOWED' ||
    !decision.auditId
  ) {
    reset('lost');
    emit('lost');
    return;
  }
  if (entry.download) download(response);
  else text.value = response.text ?? '';
}

// 本人执行请求不传账号、字段、账套或模拟参数。
async function use(entry: AccessCase) {
  if (!active || busy.value || !entry.id || !cases.value.includes(entry))
    return;
  const ticket = fence.capture();
  busy.value = true;
  text.value = '';
  issue.value = '';
  try {
    const response = await enterpriseAccess.UseAccess({ caseId: entry.id });
    if (fence.current(ticket)) display(response, entry);
  } catch (error) {
    if (!fence.current(ticket)) return;
    reset('lost');
    if ([401, 403, 409].includes(Number((error as { code?: number })?.code)))
      emit('lost');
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
    class="mb-4 space-y-3 rounded-lg border p-4"
    aria-live="polite"
  >
    <header class="flex items-center justify-between">
      <h3 class="font-semibold">{{ t('my') }}</h3>
      <Button data-testid="my-access-refresh" :loading="busy" @click="load">
        {{ t('refresh') }}
      </Button>
    </header>
    <Alert v-if="issue" type="warning" show-icon :message="t(issue)" />
    <p v-else-if="!busy && cases.length === 0" class="text-muted-foreground">
      {{ t('empty') }}
    </p>
    <div
      v-for="entry in cases"
      :key="entry.id"
      class="flex flex-wrap items-center justify-between gap-2 border-t pt-2"
      data-testid="my-case"
    >
      <div>
        <strong>{{ entry.title }}</strong>
        <p class="text-muted-foreground text-sm">
          {{ entry.day }} · {{ entry.state }}
        </p>
      </div>
      <Button
        :data-testid="entry.download ? 'download-case' : 'use-case'"
        :disabled="busy"
        @click="use(entry)"
      >
        {{ t(entry.download ? 'download' : 'use') }}
      </Button>
    </div>
    <p
      v-if="text"
      data-testid="case-text"
      class="whitespace-pre-wrap break-words"
    >
      {{ text }}
    </p>
  </section>
</template>
