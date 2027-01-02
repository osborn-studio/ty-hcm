<script setup lang="ts">
// 权限详情独立回读当前账号，不使用用户资料草稿或其他账号的已缓存数据。
import type { Row } from '../directory/model';

import type { AccessPanel } from '#/api/composables/enterprise-access';

import {
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  shallowRef,
  useId,
  watch,
} from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Drawer, message } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';
import { OsNotice, OsState } from '#/components/os';
import { bookEpoch } from '#/stores/book-epoch';

import { validTimeZone } from '../permission/role/scope-time';
import { zoneLabel } from '../presentation';
import AccessOrigin from './access-origin.vue';
import { validPanel } from './direct';
import DirectEditor from './direct-editor.vue';
import { originGroups } from './display';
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
// 一人有几个角色就分几组，看得出哪条授权来自哪个角色。
const groups = computed(() => originGroups(panel.value?.current));
const promptTitle = useId();
// 一个来源先露出五条，其余收起，避免办理区被推得很远。
const SHOWN = 5;
// 关闭仅回到本次来源，不搜索同名行。
const opener = document.activeElement;
const editor = ref<InstanceType<typeof DirectEditor>>();
const promptBox = ref<HTMLDialogElement>();
let restore: Element | null = null;

// 用户主动刷新与关闭共用草稿确认。失权、换人和保存成功仍直接清场。
let discardAction: 'close' | 'refresh' = 'close';
function requestAction(action: 'close' | 'refresh', event?: Event) {
  // 触发确认的同一 Escape 不允许再触发浏览器原生 cancel。
  event?.preventDefault();
  if (busy.value || promptBox.value?.open) return;
  // 原单待核时不能卸载编辑器，否则将丢失重试用的原请求号。
  if (action === 'refresh' && (loading.value || editor.value?.awaitingReceipt))
    return;
  discardAction = action;
  if (editor.value?.closing() === 'confirm') {
    restore = document.activeElement;
    promptBox.value?.showModal();
    promptBox.value?.querySelector<HTMLButtonElement>('[autofocus]')?.focus();
    return;
  }
  discard();
}

// 抽屉外层只接收关闭意图。候选先按原组件收起，避免打开确认。
function handleEscape(event: KeyboardEvent) {
  if (retainPopup(event)) return;
  event.stopPropagation();
  requestAction('close', event);
}

// 放弃后按本次意图重读或关闭，未改动时直接执行。
function discard() {
  if (busy.value) return;
  if (discardAction === 'refresh') {
    void read();
    return;
  }
  // 关闭时回到仍存在的原始触发器。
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
    :width="480"
    :closable="!busy"
    :keyboard="!busy"
    :mask-closable="false"
    :title="t('access')"
    root-class-name="access-panel"
    @close="requestAction('close')"
  >
    <div
      class="access-body -mx-2 max-h-[calc(100dvh-8rem)] min-h-0 scroll-pb-6 overflow-y-auto overscroll-contain px-2"
      v-grant-layer
      @keydown.esc="handleEscape"
      data-testid="access-drawer"
    >
      <div class="flex items-center justify-between gap-2">
        <h2 class="access-name">{{ row.realname || row.username }}</h2>
        <Button
          data-testid="access-refresh"
          :disabled="busy || loading || editor?.awaitingReceipt"
          @click="requestAction('refresh')"
        >
          {{ t('refresh') }}
        </Button>
      </div>
      <!-- 读取中、没有权限、读取失败、内容过期分开说。 -->
      <OsState v-if="loading" kind="loading" />
      <OsState v-if="error === 'denied'" :title="t('denied')" kind="denied" />
      <OsState
        v-else-if="error === 'failed'"
        :title="t('access')"
        kind="failed"
        @retry="requestAction('refresh')"
      />
      <OsNotice v-else-if="error" role="alert">{{ t(error) }}</OsNotice>
      <template v-if="panel">
        <section class="access-block" data-testid="access-current">
          <h3>{{ t('authority') }}</h3>
          <p class="access-hint">
            {{ t('currentBook') }} ·
            {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
            <template v-if="panel.current?.length">
              ·
              {{
                $t('osAccess.access.summary', {
                  count: panel.current.length,
                  sources: groups.length,
                })
              }}
            </template>
          </p>
          <OsState
            v-if="!panel.current?.length"
            :title="$t('osAccess.access.noCurrent')"
            class="mt-3"
            kind="empty"
          />
          <section
            v-for="group in groups"
            :key="group.key"
            class="access-origin"
            data-testid="access-origin-group"
          >
            <header>
              <h4>
                {{
                  group.source === 'ROLE'
                    ? group.label || t('unavailableName')
                    : t(group.source || 'unknown')
                }}
              </h4>
              <span v-if="group.source === 'ROLE'">{{ t('ROLE') }}</span>
              <span>
                {{ $t('osAccess.access.count', { count: group.rows.length }) }}
              </span>
            </header>
            <AccessOrigin
              v-for="(entry, index) in group.rows.slice(0, SHOWN)"
              :key="index"
              :origin="entry"
              :panel="panel"
              grouped
            />
            <details v-if="group.rows.length > SHOWN" class="access-more">
              <summary>
                {{
                  $t('osAccess.access.more', {
                    count: group.rows.length - SHOWN,
                  })
                }}
              </summary>
              <AccessOrigin
                v-for="(entry, index) in group.rows.slice(SHOWN)"
                :key="index"
                :origin="entry"
                :panel="panel"
                grouped
              />
            </details>
          </section>
        </section>
        <dialog
          ref="promptBox"
          :aria-labelledby="promptTitle"
          class="access-prompt"
          @keydown.esc.stop.prevent="resume"
          @cancel.prevent="resume"
        >
          <h3 :id="promptTitle">{{ $t('osAccess.access.unsaved') }}</h3>
          <p>{{ $t('osAccess.access.unsavedHint') }}</p>
          <!-- 焦点先落在继续编辑，误按回车不会丢内容。 -->
          <div>
            <Button data-testid="grant-discard" @click="discard">
              {{ $t('osAccess.access.discard') }}
            </Button>
            <Button
              autofocus
              data-testid="grant-continue"
              type="primary"
              @click="resume"
            >
              {{ $t('osAccess.access.keepEditing') }}
            </Button>
          </div>
        </dialog>
        <DirectEditor
          ref="editor"
          @cancel="requestAction('close')"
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
<style scoped src="./access.css"></style>
<style scoped>
/* 分区之间用间隔排开。不用外边距，弹窗才能留在屏幕中间。 */
.access-body {
  display: flex;
  flex-direction: column;
  gap: var(--os-s5);
  line-height: var(--os-lh);
}

/* 内容多时整块滚动，分区自己不压缩。 */
.access-body > * {
  flex: none;
}

.access-name {
  min-width: 0;
  margin: 0;
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
  overflow-wrap: anywhere;
}

/* 一个来源一组，组名写角色名。 */
.access-origin {
  padding: var(--os-s3) 0;
  border-bottom: var(--os-bw) solid var(--os-line);
}

.access-origin > header {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s2);
  align-items: baseline;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.access-origin h4 {
  margin: 0;
  font-size: var(--os-t-md);
  font-weight: var(--os-w-medium);
  color: var(--os-ink);
  overflow-wrap: anywhere;
}

/* 同一来源有几条时，每条之间留一道线。 */
.access-origin dl + dl {
  padding-top: var(--os-s2);
  margin-top: var(--os-s2);
  border-top: var(--os-bw) dashed var(--os-line);
}

.access-prompt {
  width: min(var(--os-dialog), calc(100vw - var(--os-s6)));
  padding: var(--os-s5);
  margin: auto;
  color: var(--os-ink);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
  box-shadow: var(--os-shadow);
}

.access-prompt::backdrop {
  background: var(--os-scrim);
}

.access-prompt h3 {
  margin: 0 0 var(--os-s1);
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
}

.access-prompt p {
  margin: 0 0 var(--os-s5);
  color: var(--os-ink-2);
}

.access-prompt > div {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}
</style>
<style>
/* 侧栏的关闭按钮画在组件外面，点击区在这里补足 44。 */
.access-panel .ant-drawer-close {
  min-width: 44px;
  min-height: 44px;
}
</style>
