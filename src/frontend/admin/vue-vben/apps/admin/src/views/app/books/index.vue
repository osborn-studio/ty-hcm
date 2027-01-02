<script setup lang="ts">
// 待选状态与已选后的切换入口共用同一目录，候选严格绑定本次登录。
import {
  computed,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
} from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Modal } from 'ant-design-vue';

import {
  OsCard,
  OsList,
  OsNotice,
  OsPage,
  OsRow,
  OsState,
  OsStatus,
} from '#/components/os';
import { useAuthStore } from '#/stores';

import { bindPendingPage } from '../../../stores/book-monitor';
import { bookSummary } from './book-summary';
// 本页与工作台共用选账状态。
import { hasChanged } from '../workbench/state';
import Booking from './booking.vue';
import { bookMessages } from './messages';
import { useBooks } from './use-books';

defineOptions({ name: 'EnterpriseBooks' });
const { t, locale } = useI18n({ messages: bookMessages, useScope: 'local' });
const auth = useAuthStore();
const { enabled, session } = useBooks(true);
const changed = hasChanged();
const target = ref(''); // 正在进入的账套名称
let confirming = false;

// 标题写现状。读取中和读取失败时还不知道现状，只写页面名。
const title = computed(() => {
  const { issue, items, state } = session;
  if (issue || (session.busy && items.length === 0)) return t('title');
  if (state.mode === 'limited') return $t('osAccess.books.none');
  if (state.mode === 'select')
    return $t('osAccess.books.pick', { count: items.length });
  const name = items.find((item) => item.id === state.bookId)?.name;
  return name ? $t('osAccess.books.now', { name }) : t('title');
});

// 候选还在又在处理，就是正在进入账套。开账提交有自己的按钮状态。
const moving = computed(() => {
  if (!session.busy || session.review || session.items.length === 0) return '';
  return target.value || (session.items[0]?.name ?? '');
});

// 有别的账套可进，才需要说明切换会怎样。
const switchable = computed(
  () => session.items.length > 1 || session.state.mode === 'select',
);

// 待选页重新获得焦点时核对当前候选，不能覆盖操作中的确认。
function refreshPending() {
  if (!document.hidden && !confirming) void session.refreshPending();
}

// 只监听活动中的账套页面，路由缓存不能替用户选账。
function listen() {
  bindPendingPage(refreshPending);
  window.addEventListener('focus', refreshPending);
}
function detach() {
  bindPendingPage(undefined);
  window.removeEventListener('focus', refreshPending);
}
onMounted(listen);
onActivated(listen);
onDeactivated(detach);
onBeforeUnmount(detach);

// 记下去哪个账套，处理中写得出名字。
async function change(id: string, name?: string) {
  target.value = name ?? '';
  await session.select(id);
  target.value = '';
}

// 首选直接进入，已有选择时须确认放弃未保存内容。
function enter(id: string, name?: string) {
  if (confirming || session.busy || session.review) return;
  if (!session.state.bookId) return change(id, name);
  confirming = true;
  Modal.confirm({
    title: t('changeRange'),
    content: t('switchWarning', { name }),
    okText: t('confirmSwitch'),
    cancelText: t('cancel'),
    onCancel: () => {
      confirming = false;
    },
    onOk: () => {
      confirming = false;
      return change(id, name);
    },
  });
}
</script>
<template>
  <OsPage v-if="enabled" data-testid="book-page" :title="title">
    <!-- 菜单能力在当前会话中生效后才呈现选账页。 -->
    <!-- 待选与受限状态均可重新核验，也可直接退出。 -->
    <template #actions>
      <Button
        data-testid="book-refresh"
        :disabled="session.busy || Boolean(session.review)"
        @click="session.load()"
      >
        {{ t('refresh') }}
      </Button>
      <!-- 无法进入业务时仍可退出当前登录。 -->
      <Button
        data-testid="book-logout"
        :disabled="session.busy"
        @click="auth.logout(false)"
      >
        {{ t('exit') }}
      </Button>
    </template>
    <OsNotice
      v-if="changed"
      data-testid="book-access-changed"
      kind="warn"
      role="alert"
    >
      {{ t('accessChanged') }}
    </OsNotice>
    <!-- 识别开账成功与随后读取失败，避免重复开账。 -->
    <OsNotice
      v-if="session.created"
      data-testid="book-issued"
      kind="good"
      role="status"
    >
      {{ t('created', { name: session.created.name }) }}
    </OsNotice>
    <!-- 网络和授权错误与正常受限状态分开。开账没成的原因写在核对页里。 -->
    <OsNotice
      v-if="session.issue && !session.review"
      data-testid="book-error"
      kind="bad"
    >
      {{ t(session.issue) }}
    </OsNotice>
    <!-- 进入账套要几秒，期间写明去哪里、别关窗口。 -->
    <OsNotice v-if="moving" data-testid="book-moving" role="status">
      {{ $t('osAccess.books.moving', { name: moving }) }}
    </OsNotice>
    <!-- 加载期间不提前判定没有可用账套。 -->
    <OsState v-if="session.busy && session.items.length === 0" kind="loading" />
    <!-- 无候选时不显示未获权的组织资料。 -->
    <OsState
      v-else-if="!session.issue && session.state.mode === 'limited'"
      data-testid="book-limited"
      kind="empty"
      :title="t('limited')"
    >
      <p>{{ $t('osAccess.books.limitedNext') }}</p>
    </OsState>
    <!-- 当前已选项可回到工作台。进入其他账套会整体重建菜单。 -->
    <div
      v-if="session.items.length > 0"
      class="books"
      :class="{ 'books-two': switchable }"
    >
      <OsCard :count="session.items.length" :title="t('details')">
        <p v-if="session.state.mode === 'select'" data-testid="book-pending">
          {{ t('prompt') }}
        </p>
        <!-- 同名候选按可见组织范围区分。 -->
        <OsList :label="t('details')">
          <OsRow v-for="item in session.items" :key="item.id">
            {{ item.name }}
            <template #meta>
              <!-- 只有服务器仍认可当前选择时才显示已选标记。 -->
              <OsStatus
                v-if="session.state.bookId === item.id"
                data-testid="book-current"
                kind="good"
              >
                {{ t('current') }}
              </OsStatus>
              <span>{{ bookSummary(item, locale) }}</span>
              <span>
                {{
                  t(
                    item.enterpriseManagement && item.admin
                      ? 'enterprise'
                      : item.admin
                        ? 'admin'
                        : 'standard',
                  )
                }}
              </span>
            </template>
            <!-- 选账由后端再次复核。 -->
            <template #action>
              <RouterLink
                v-if="session.state.bookId === item.id"
                class="books-home"
                data-testid="book-workspace"
                to="/app/workbench"
              >
                {{ t('workspace') }}
              </RouterLink>
              <Button
                v-else-if="item.id"
                :aria-label="
                  $t(
                    session.state.bookId
                      ? 'osAccess.books.switchTo'
                      : 'osAccess.books.enter',
                    { name: item.name },
                  )
                "
                :data-testid="`book-${item.id}`"
                :disabled="session.busy || Boolean(session.review)"
                @click="enter(item.id, item.name)"
              >
                {{ t(session.state.bookId ? 'switch' : 'select') }}
              </Button>
            </template>
          </OsRow>
        </OsList>
        <p v-if="!switchable">{{ $t('osAccess.books.only') }}</p>
      </OsCard>
      <!-- 切换前先说清会变什么、会丢什么、之后到哪里。 -->
      <OsCard v-if="switchable" :title="$t('osAccess.books.effectTitle')">
        <ul class="books-effects">
          <li>{{ t('explain') }}</li>
          <li>{{ $t('osAccess.books.effectSaved') }}</li>
          <li>{{ $t('osAccess.books.effectHome') }}</li>
        </ul>
      </OsCard>
    </div>
    <!-- 没有有效核准组合时不提供开账动作。 -->
    <Booking v-if="session.openings.length > 0" :session="session" />
  </OsPage>
</template>
<style scoped>
.books {
  display: grid;
  gap: var(--os-s4);
  align-items: start;
}

/* 说明放右边，窄屏排到清单下面。 */
.books-two {
  grid-template-columns: minmax(0, 1fr) var(--os-aside);

  @media (width <= 1180px) {
    grid-template-columns: minmax(0, 1fr);
  }
}

.books p {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 链接也要有 44 高的点击区。 */
.books-home {
  display: inline-flex;
  align-items: center;
  min-height: var(--os-ctl);
  font-weight: var(--os-w-medium);
  color: var(--os-ink);
  text-decoration: underline;
  text-decoration-color: var(--os-line-control);
  text-underline-offset: 3px;
}

.books-effects {
  padding-left: 20px;
  margin: 0;
  list-style: disc;
}

.books-effects li {
  padding: 2px 0;
}
</style>
