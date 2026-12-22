<script setup lang="ts">
// 权限详情独立回读当前账号，不使用用户资料草稿或其他账号的已缓存数据。
import type { Row } from '../directory/model';

import type { AccessPanel } from '#/api/composables/enterprise-access';

import { nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button, Drawer, message, Spin } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';
import { bookEpoch } from '#/stores/book-epoch';

import { validTimeZone } from '../permission/role/scope-time';
import { zoneLabel } from '../presentation';
import AccessOrigin from './access-origin.vue';
import { validPanel } from './direct';
import DirectEditor from './direct-editor.vue';
import { messages } from './messages';
import { retainPopup, vGrantLayer } from './reason';
import Simulation from './simulation.vue';

const props = defineProps<{ actor: number; row: Row }>();
const emit = defineEmits<{ close: [] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const panel = shallowRef<AccessPanel>();
const busy = ref(false);
const loading = ref(false);
const error = ref('');
let version = 0;
// 关闭仅回到本次来源，不搜索同名行。
const opener = document.activeElement;
const editor = ref<InstanceType<typeof DirectEditor>>();
const promptBox = ref<HTMLDialogElement>();
let restore: Element | null = null;

// 已改草稿的取消、关闭与 Esc 统一处理。失权清理不经过询问。
function requestClose(event?: Event) {
  // 触发确认的同一 Escape 不允许再触发浏览器原生 cancel。
  event?.preventDefault();
  if (busy.value || promptBox.value?.open) return;
  if (editor.value?.closing() === 'confirm') {
    restore = document.activeElement;
    promptBox.value?.showModal();
    promptBox.value?.querySelector<HTMLButtonElement>('[autofocus]')?.focus();
    return;
  }
  dismiss();
}

// 抽屉外层只接收关闭意图。候选先按原组件收起，避免打开确认。
function handleEscape(event: KeyboardEvent) {
  if (retainPopup(event)) return;
  event.stopPropagation();
  requestClose(event);
}

// 确认关闭时，先收起顶层，回到仍存在的原始触发器。
function dismiss() {
  if (busy.value) return;
  promptBox.value?.close();
  emit('close');
  void nextTick(() => {
    if (opener instanceof HTMLElement && opener.isConnected) opener.focus();
  });
}

// 继续编辑保持所有原始字段和错误。
function resume() {
  promptBox.value?.close();
  if (restore instanceof HTMLElement && restore.isConnected) restore.focus();
}

// 清除过期、失权或其他用户的快照和所有关联内容。
function clear(issue = '') {
  promptBox.value?.close();
  restore = null;
  version++;
  panel.value = undefined;
  loading.value = false;
  busy.value = false;
  error.value = issue;
}

// 先核实本次登录和选择，不在切换或冲突期间读面板。
function confirmedEpoch() {
  const epoch = bookEpoch.capture();
  if (
    epoch?.book &&
    !epoch.pending &&
    !epoch.conflict &&
    bookEpoch.current(epoch)
  )
    return epoch;
}

// 同账切回也是新选择，旧登录或旧选账的整包一致不能作为回填依据。
function acceptPanel(
  value: AccessPanel,
  userId: number,
  epoch: NonNullable<ReturnType<typeof confirmedEpoch>>,
) {
  if (
    !bookEpoch.current(epoch) ||
    epoch.book !== value.bookId ||
    userId !== props.row.id
  )
    return clear('stale');
  if (!validTimeZone(value.timeZone)) return clear('timeZone');
  if (!validPanel(value, userId)) return clear('stale');
  panel.value = value;
}

// 与新授权、模拟及历史同一来源，目标不符时禁止展示和继续办理。
async function read() {
  clear();
  const current = version;
  const userId = props.row.id;
  const epoch = confirmedEpoch();
  if (!userId) return clear('denied');
  if (!epoch) return clear('stale');
  loading.value = true;
  try {
    const value = await enterpriseAccess.ReadAccess({ userId });
    if (current === version) acceptPanel(value, userId, epoch);
  } catch (error_) {
    if (current !== version) return;
    const code = Number((error_ as { code?: number })?.code);
    clear([401, 403].includes(code) ? 'denied' : 'failed');
  } finally {
    if (current === version) loading.value = false;
  }
}
// 保存成功后销毁旧预览及模拟结果，重新核对授权。
function saved() {
  message.success(t('done'));
  void read();
}
watch([() => props.row.id, () => props.actor], read, { immediate: true });
onBeforeUnmount(() => clear());
</script>
<template>
  <Drawer
    :open="true"
    :width="720"
    :closable="!busy"
    :keyboard="!busy"
    :mask-closable="false"
    :title="t('access')"
    @close="requestClose()"
  >
    <div
      class="max-h-[calc(100dvh-8rem)] min-h-0 scroll-pb-6 space-y-5 overflow-y-auto overscroll-contain pr-2"
      v-grant-layer
      @keydown.esc="handleEscape"
      data-testid="access-drawer"
    >
      <div class="flex items-center justify-between gap-2">
        <h2 class="font-semibold">
          {{ row.realname || row.username }}
        </h2>
        <Button
          data-testid="access-refresh"
          :disabled="busy || loading"
          @click="read"
        >
          {{ t('refresh') }}
        </Button>
      </div>
      <Spin v-if="loading" />
      <Alert v-if="error" type="warning" show-icon :message="t(error)" />
      <template v-if="panel">
        <section data-testid="access-current">
          <h3 class="font-semibold">
            {{ t('authority') }} · {{ t('currentBook') }} ·
            {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
          </h3>
          <p v-if="!panel.current?.length" class="text-muted-foreground">
            {{ t('noRows') }}
          </p>
          <AccessOrigin
            v-for="(entry, index) in panel.current"
            :key="index"
            :origin="entry"
            :panel="panel"
          />
        </section>
        <dialog
          ref="promptBox"
          aria-label="放弃更改"
          class="bg-card text-foreground m-auto rounded-lg p-6 shadow-lg"
          @keydown.esc.stop.prevent="resume"
          @cancel.prevent="resume"
        >
          <p class="mb-4">授权内容尚未保存，是否放弃更改？</p>
          <button
            autofocus
            type="button"
            class="mr-4"
            data-testid="grant-continue"
            @click="resume"
          >
            继续编辑
          </button>
          <button type="button" data-testid="grant-discard" @click="dismiss">
            放弃更改
          </button>
        </dialog>
        <DirectEditor
          ref="editor"
          @cancel="requestClose()"
          :panel="panel"
          :writable="actor > 0 && row.id !== actor"
          @pending="busy = $event"
          @saved="saved"
          @denied="clear('denied')"
        />
        <Simulation :panel="panel" @denied="clear('denied')" />
      </template>
    </div>
  </Drawer>
</template>
