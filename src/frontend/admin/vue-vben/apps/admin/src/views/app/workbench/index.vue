<script setup lang="ts">
// 整合版本人工作台沿用原来的授权范围查询，管理动作从已获权的目录进入。
import { computed, ref, watch } from 'vue';

import { Page } from '@vben/common-ui';
import { useI18n } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';
import { findMenuByPath } from '@vben/utils';

import { Button } from 'ant-design-vue';

import { bookEpoch } from '#/stores/book-epoch';
import PersonalScopes from '#/views/hcm/home/personal-scopes.vue';

import MyAccess from '../access/my-access.vue';
import { settingsEntry } from '../books/book-summary';
import { useBooks } from '../books/use-books';
import WorkflowDesk from '../workflow/workflow-desk.vue';
import { type Area, changedAreas, deniedItems, markChanged } from './state';

defineOptions({ name: 'WorkspaceHome' });
const { t } = useI18n({
  useScope: 'local',
  messages: {
    'zh-CN': {
      users: '用户管理',
      roles: '角色管理',
      books: '系统设置 · 业务账套',
      current: '当前账套',
      retry: '暂时无法读取，请重试',
      unavailable: '本账套未开放用户与角色管理，其他可办事项请查看当前菜单。',
      lost: '事项或权限已变化，请刷新',
      changed: '当前权限已变化，请重新核对账套',
      review: '主动复核',
      emptyCombined: '当前没有可办事项或待办，可刷新核对',
      sections: '可办事项与流程待办',
    },
    'en-US': {
      users: 'Users',
      roles: 'Roles',
      books: 'System settings · Business books',
      current: 'Current book',
      retry: 'Cannot verify your book. Return to Books to refresh.',
      unavailable:
        'User and role administration are unavailable in this book. Check the menu for available actions.',
      lost: 'The item or access changed. Refresh to review.',
      changed: 'Your access changed. Review the current book.',
      review: 'Review now',
      emptyCombined: 'No available actions or pending work. Refresh to verify.',
      sections: 'Available actions and workflow',
    },
  },
});
const user = useUserStore();
const access = useAccessStore();
// 已选账套按当前会话回读，旧版工作台不需要账套服务。
const { enabled, session } = useBooks();
const current = computed(() =>
  session.items.find((row) => row.id === session.state.bookId),
);
const ready = computed(
  () =>
    !enabled.value ||
    Boolean(
      current.value &&
        !session.issue &&
        !session.busy &&
        !access.accessCodes.includes('hcm:books:required'),
    ),
);
const showBooks = computed(
  () =>
    enabled.value &&
    settingsEntry(current.value, session.openings?.length ?? 0),
);
// 重查 books 临时清空 current，不等于真正换账。
const changes = ref(changedAreas());
// 仅接收当前工作台已获权流程清单的同账时区。
const deskZone = ref<string>();
const refused = deniedItems();
const blocked = ref(refused.cases);
const refusedFlow = ref(refused.flow);
// 每个区域只在本轮主动复核的第一次成功响应上解除原因。
const reviewing = new Set<Area>();
const workRevision = ref(0);
// 只将到期引起的下一轮挂载标记为自动复核。
const rechecking = ref(false);
const caseCount = ref<number>();
const pendingCount = ref<string>();
// 区域拒绝优先展示账套复核提示，单项拒绝独立保留。
const notice = computed(() => {
  if (changes.value.size > 0) return 'changed';
  return blocked.value.size > 0 || refusedFlow.value.size > 0 ? 'lost' : '';
});
const emptyCombined = computed(
  () =>
    ready.value &&
    !notice.value &&
    caseCount.value === 0 &&
    pendingCount.value === '0',
);
let previous = '';
let reloading = false;
// 清除新代次的旧空态，未获得两项真实结果时不报零。
function invalidate() {
  deskZone.value = undefined;
  caseCount.value = undefined;
  pendingCount.value = undefined;
  workRevision.value++;
}
// 只有真正换身份或已确认换账才丢弃原原因。
function clearContext() {
  changes.value.clear();
  blocked.value.clear();
  refusedFlow.value.clear();
  reviewing.clear();
  rechecking.value = false;
  markChanged(changes.value);
  invalidate();
}
watch(() => user.userInfo?.id, clearContext, { flush: 'sync' });
watch(
  () => current.value?.id,
  (id) => {
    if (!id) return invalidate();
    if (previous && previous !== id) clearContext();
    previous = id;
  },
  { immediate: true, flush: 'sync' },
);
// 在选账状态机整页跳转前写入告警代次。
watch(
  () => session.expired,
  (expired) => {
    if (expired) {
      changes.value.add('scope');
      markChanged(changes.value);
    }
  },
  { flush: 'sync' },
);
// 所有子树事件均绑定当前挂载、身份和选择代次。
const listeners = computed(() => {
  const revision = workRevision.value;
  const book = current.value?.id;
  const epoch = bookEpoch.capture();
  const valid = () =>
    revision === workRevision.value &&
    book === current.value?.id &&
    bookEpoch.current(epoch) &&
    ready.value;
  return {
    zone: (zone: string | undefined) => {
      if (valid()) deskZone.value = zone;
    },
    loss: (area: Area, reason: string, id?: string) => {
      if (valid()) lost(area, reason, id);
    },
    expiry: (event: { bookId: string; generation: number }) => {
      if (
        valid() &&
        event?.bookId === book &&
        Number.isSafeInteger(event.generation) &&
        event.generation > 0
      )
        void reload(false);
    },
    checked: (area: Area, value: number | string, conflict = false) => {
      if (valid()) checked(area, value, conflict);
    },
  };
});
// 同一拒绝只触发一次自动重读，矛盾候选不得恢复为可用。
function lost(area: Area, reason: string, id?: string) {
  reviewing.delete(area);
  const prior = changes.value.has(area);
  if (reason === 'lost' && id) {
    const denied = area === 'flow' ? refusedFlow.value : blocked.value;
    if (denied.has(id)) return;
    denied.add(id);
  } else {
    changes.value.add(area);
    markChanged(changes.value);
    if (prior) return;
  }
  void reload(false, false);
}
// 主动复核只解除成功区的原因，其他区域不得代为确认。
function checked(area: Area, value: number | string, conflict: boolean) {
  if (area === 'cases') caseCount.value = Number(value);
  if (area === 'flow') pendingCount.value = String(value);
  if (!reviewing.delete(area) || conflict) return;
  changes.value.delete(area);
  if (area === 'cases') blocked.value.clear();
  if (area === 'flow') refusedFlow.value.clear();
  markChanged(changes.value);
  if (!notice.value) reviewing.clear();
}
// 会话加载负责清空当前账，新子树只在同账核实后挂载一次。
async function reload(manual: boolean, remount = true) {
  if (reloading || session.busy) return;
  reloading = true;
  rechecking.value = !manual && remount;
  reviewing.clear();
  if (manual)
    for (const area of ['scope', 'cases', 'flow'] as const) reviewing.add(area);
  // 拒绝后的重挂只由真实候选清空触发，不能靠本地请求直接恢复被拒区域。
  if (remount) invalidate();
  try {
    await session.load(true);
  } finally {
    reloading = false;
  }
}
// 仅显式复核允许解除持续告警。
function review() {
  void reload(true);
}
const shortcuts = [
  { path: '/app/opm/user/list', code: 'directory:user:read', label: 'users' },
  { path: '/app/permission/role', code: 'directory:role:read', label: 'roles' },
];
const links = computed(() =>
  shortcuts.filter(
    (s) =>
      access.accessCodes.includes(s.code) &&
      findMenuByPath(access.accessMenus, s.path),
  ),
);
</script>
<template>
  <Page auto-content-height>
    <section class="bg-card rounded-lg p-6" data-testid="workspace">
      <h2 class="mb-3 text-lg font-semibold">
        {{ user.userInfo?.realname || user.userInfo?.username }}
      </h2>
      <!-- 在权限与菜单同时开放时展示选账入口。 -->
      <div v-if="enabled" class="mb-4 flex flex-wrap items-center gap-4">
        <span v-if="current" data-testid="workbench-book">
          {{ t('current') }} · {{ current.name }}
        </span>
        <RouterLink
          v-if="showBooks"
          class="text-primary"
          data-testid="shortcut-books"
          to="/app/books"
        >
          {{ t('books') }}
        </RouterLink>
      </div>
      <!-- 告警以正文渲染，自动挂载不会产生瞬时空白。 -->
      <div
        v-if="notice || session.issue"
        role="alert"
        class="mb-3 flex items-center gap-3 text-amber-700"
        data-testid="workbench-notice"
      >
        <span v-if="notice">{{ t(notice) }}</span>
        <span v-if="session.issue">{{ t('retry') }}</span>
        <Button
          v-if="!session.expired"
          size="small"
          data-testid="workbench-review"
          :disabled="session.busy"
          @click="review"
        >
          {{ t('review') }}
        </Button>
      </div>
      <PersonalScopes
        v-if="ready"
        :key="`scope:${workRevision}`"
        :book-id="current?.id"
        :rechecking="rechecking"
        :time-zone="deskZone"
        @failed="reviewing.delete('scope')"
        @lost="listeners.loss('scope', $event)"
        @checked="listeners.checked('scope', $event)"
        @expiry="listeners.expiry"
      />
      <!-- 两个独立来源并列展示，不从范围名称或条数推导动作。 -->
      <div
        v-if="enabled && ready && current?.id"
        class="mt-3 grid items-start gap-3 xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]"
      >
        <MyAccess
          :key="`cases:${workRevision}`"
          :blocked="blocked"
          @failed="reviewing.delete('cases')"
          @lost="(reason, id) => listeners.loss('cases', reason, id)"
          @loading="caseCount = undefined"
          @checked="
            (count, conflict) => listeners.checked('cases', count, conflict)
          "
        />
        <WorkflowDesk
          :key="`work:${workRevision}`"
          :book-id="current.id"
          :blocked="refusedFlow"
          @zone="listeners.zone"
          @failed="reviewing.delete('flow')"
          @loading="pendingCount = undefined"
          @lost="(reason, id) => listeners.loss('flow', reason, id)"
          @checked="
            (count, conflict) => listeners.checked('flow', count, conflict)
          "
        />
      </div>
      <details
        open
        v-if="emptyCombined"
        class="mb-3 rounded-lg border p-3"
        data-testid="workbench-empty"
      >
        <summary>{{ t('sections') }}</summary>
        <p>{{ t('emptyCombined') }}</p>
        <Button size="small" data-testid="empty-review" @click="review">
          {{ t('review') }}
        </Button>
      </details>
      <div v-if="ready" class="mb-4 flex gap-4">
        <RouterLink
          v-for="item in links"
          :key="item.path"
          :to="item.path"
          class="text-primary"
          :data-testid="`shortcut-${item.label}`"
        >
          {{ t(item.label) }}
        </RouterLink>
        <span
          v-if="links.length === 0"
          class="text-muted-foreground"
          data-testid="no-access"
        >
          {{ t('unavailable') }}
        </span>
      </div>
    </section>
  </Page>
</template>
