<script setup lang="ts">
// 没有人事待办的人，今日就是这一页：先说现在有几件等他，再列可办事项、流程待办和授权范围。
// 整合版本人工作台沿用原来的授权范围查询，管理动作从已获权的目录进入。
import { computed, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';
import { findMenuByPath } from '@vben/utils';

import { Button } from 'ant-design-vue';

import { OsNotice, OsPage, OsSlab } from '#/components/os';
import { bookEpoch } from '#/stores/book-epoch';
import PersonalScopes from '#/views/hcm/home/personal-scopes.vue';

import MyAccess from '../access/my-access.vue';
import { settingsEntry } from '../books/book-summary';
import { useBooks } from '../books/use-books';
import WorkflowDesk from '../workflow/workflow-desk.vue';
import { type Area, changedAreas, deniedItems, markChanged } from './state';
import PlainLink from './today/plain-link.vue';

defineOptions({ name: 'WorkspaceHome' });
const props = defineProps<{
  /** 作为单独的组织待办显示：说法按组织变更，不重复首页的快捷入口。 */
  org?: boolean;
}>();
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
      headBook: '还没有选账套',
      headCases: '没有流程等你，有 {n} 件事可以办',
      headChanged: '权限有变化，先核对再办',
      headIssue: '没有读到当前账套',
      headLoading: '正在读取等你的事',
      headNoFlow: '没有流程等你处理',
      headNone: '现在没有事等你',
      headPlain: '今日',
      headUnread: '没有读到流程待办',
      headWork: '{n} 件流程等你处理',
      firstEyebrow: '先做这件',
      firstWhy: '这些流程轮到你了，办完才能往下走。',
      firstGo: '去看流程待办',
      flow: '流程待办',
      // 单独的组织待办页换用的说法。
      orgCases: '没有组织变更等你，有 {n} 件事可以办',
      orgLoading: '正在读取等你的组织变更',
      orgNoFlow: '没有组织变更等你处理',
      orgNone: '现在没有组织变更等你',
      orgUnread: '没有读到组织待办',
      orgWork: '{n} 件组织变更等你处理',
      orgWhy: '这些组织变更轮到你了，办完才能往下走。',
      orgGo: '去看这些变更',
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
      headBook: 'No book selected yet',
      headCases: 'No workflow is waiting for you. Available actions: {n}',
      headChanged: 'Your access changed. Review before you continue',
      headIssue: 'Your current book was not loaded',
      headLoading: 'Loading what is waiting for you',
      headNoFlow: 'No workflow is waiting for you',
      headNone: 'Nothing is waiting for you now',
      headPlain: 'Today',
      headUnread: 'Your workflow was not loaded',
      headWork: 'Workflow items waiting for you: {n}',
      firstEyebrow: 'Do this first',
      firstWhy: 'These items are your turn. They cannot move on without you.',
      firstGo: 'Go to workflow',
      flow: 'Workflow',
      // 单独的组织待办页换用的说法。
      orgCases:
        'No organization requests are waiting for you. Available actions: {n}',
      orgLoading: 'Loading organization requests',
      orgNoFlow: 'No organization requests are waiting for you',
      orgNone: 'No organization requests are waiting for you now',
      orgUnread: 'Your organization requests were not loaded',
      orgWork: 'Organization requests waiting for you: {n}',
      orgWhy:
        'These organization requests are your turn. They cannot move on without you.',
      orgGo: 'Go to these requests',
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
// 流程清单这次没有读到。没读到和没有待办是两回事。
const flowFailed = ref(false);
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
  flowFailed.value = false;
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
  if (area === 'flow') {
    pendingCount.value = String(value);
    flowFailed.value = false;
  }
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
// 流程清单开始重读，旧件数作废。
function flowLoading() {
  pendingCount.value = undefined;
  flowFailed.value = false;
}
// 流程清单读取失败，主动复核也不算通过。
function flowLost() {
  reviewing.delete('flow');
  flowFailed.value = true;
}
// 轮到我处理的流程件数。有提醒没处理时先核对，不催着办。
const waiting = computed(() =>
  ready.value && !notice.value && pendingCount.value !== '0'
    ? pendingCount.value
    : undefined,
);
// 单独的组织待办页换用的说法，其余照首页。
const orgWords = {
  firstGo: 'orgGo',
  firstWhy: 'orgWhy',
  headCases: 'orgCases',
  headLoading: 'orgLoading',
  headNoFlow: 'orgNoFlow',
  headNone: 'orgNone',
  headUnread: 'orgUnread',
  headWork: 'orgWork',
};
// 首页说流程，单独的组织待办页说组织变更。
function say(key: keyof typeof orgWords, n?: number | string) {
  return t(props.org ? orgWords[key] : key, { n });
}
// 标题先说账套和权限的问题，再说有几件事等我。
const heading = computed(() => {
  if (notice.value) return t('headChanged');
  if (session.issue) return t('headIssue');
  if (!enabled.value) return t('headPlain');
  if (session.busy) return say('headLoading');
  return current.value ? workHeading() : t('headBook');
});
// 两块件数来自各自的读取结果，没读到就直接说。
function workHeading() {
  if (waiting.value) return say('headWork', waiting.value);
  if (flowFailed.value) return say('headUnread');
  if (pendingCount.value === undefined) return say('headLoading');
  if (caseCount.value === undefined) return say('headNoFlow');
  return caseCount.value > 0
    ? say('headCases', caseCount.value)
    : say('headNone');
}
// 流程待办这一块。蓝块的按钮把焦点带过来，浏览器会一起滚动到位。
const flow = ref<HTMLElement>();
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
  <OsPage :title="heading">
    <!-- 说明行写是谁、在哪个账套，有设置权限时给出选账入口。 -->
    <template #description>
      <span class="workbench-about">
        <span>{{ user.userInfo?.realname || user.userInfo?.username }}</span>
        <span v-if="enabled && current" data-testid="workbench-book">
          {{ t('current') }} · {{ current.name }}
        </span>
        <PlainLink
          v-if="enabled && showBooks"
          data-testid="shortcut-books"
          to="/app/books"
        >
          {{ t('books') }}
        </PlainLink>
      </span>
    </template>
    <section class="workbench" data-testid="workspace">
      <!-- 告警以正文渲染，自动挂载不会产生瞬时空白。 -->
      <OsNotice
        v-if="notice || session.issue"
        data-testid="workbench-notice"
        kind="bad"
      >
        <span v-if="notice">{{ t(notice) }}</span>
        <span v-if="session.issue">{{ t('retry') }}</span>
        <template v-if="!session.expired" #action>
          <Button
            size="small"
            data-testid="workbench-review"
            :disabled="session.busy"
            @click="review"
          >
            {{ t('review') }}
          </Button>
        </template>
      </OsNotice>
      <!-- 有流程轮到我时才放蓝块，整页只有这一块。 -->
      <OsSlab
        v-if="waiting"
        :eyebrow="t('firstEyebrow')"
        :reason="say('firstWhy')"
        :title="say('headWork', waiting)"
      >
        <Button
          class="workbench-first"
          data-testid="workbench-first"
          type="primary"
          @click="flow?.focus()"
        >
          {{ say('firstGo') }}
        </Button>
      </OsSlab>
      <OsNotice v-if="emptyCombined" data-testid="workbench-empty">
        {{ t('emptyCombined') }}
        <template #action>
          <Button size="small" data-testid="empty-review" @click="review">
            {{ t('review') }}
          </Button>
        </template>
      </OsNotice>
      <!-- 授权范围在前，宽屏时排到右栏。可办事项和流程待办各有来源，不从范围推导动作。 -->
      <div
        v-if="ready"
        class="workbench-blocks"
        :class="{ 'workbench-two': enabled && current?.id }"
      >
        <PersonalScopes
          :key="`scope:${workRevision}`"
          :book-id="current?.id"
          :rechecking="rechecking"
          :time-zone="deskZone"
          @failed="reviewing.delete('scope')"
          @lost="listeners.loss('scope', $event)"
          @checked="listeners.checked('scope', $event)"
          @expiry="listeners.expiry"
        />
        <div v-if="enabled && current?.id" class="workbench-work">
          <MyAccess
            :key="`cases:${workRevision}`"
            class="workbench-block"
            :blocked="blocked"
            @failed="reviewing.delete('cases')"
            @lost="(reason, id) => listeners.loss('cases', reason, id)"
            @loading="caseCount = undefined"
            @checked="
              (count, conflict) => listeners.checked('cases', count, conflict)
            "
          />
          <div
            ref="flow"
            :aria-label="t('flow')"
            class="workbench-flow"
            role="group"
            tabindex="-1"
          >
            <WorkflowDesk
              :key="`work:${workRevision}`"
              class="workbench-block"
              :book-id="current.id"
              :blocked="refusedFlow"
              @zone="listeners.zone"
              @failed="flowLost"
              @loading="flowLoading"
              @lost="(reason, id) => listeners.loss('flow', reason, id)"
              @checked="
                (count, conflict) => listeners.checked('flow', count, conflict)
              "
            />
          </div>
        </div>
      </div>
      <div v-if="ready && !org" class="workbench-links">
        <PlainLink
          v-for="item in links"
          :key="item.path"
          :to="item.path"
          :data-testid="`shortcut-${item.label}`"
        >
          {{ t(item.label) }}
        </PlainLink>
        <span
          v-if="links.length === 0"
          class="text-muted-foreground"
          data-testid="no-access"
        >
          {{ t('unavailable') }}
        </span>
      </div>
    </section>
  </OsPage>
</template>
<style scoped>
.workbench,
.workbench-work {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
  min-width: 0;
}

.workbench-blocks {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s4);
  align-items: start;
}

/* 宽屏两栏：事情在左，授权范围在右。窄屏照源码顺序往下排。 */
.workbench-two {
  @media (width > 1180px) {
    grid-template-columns: minmax(0, 1fr) var(--os-aside);
    gap: 20px;
  }
}

.workbench-two > :first-child {
  @media (width > 1180px) {
    grid-row: 1;
    grid-column: 2;
  }
}

/* 两块自带下边距，间距统一由上面的 gap 给。 */
.workbench .workbench-block {
  margin-bottom: 0;
  background: var(--os-surface);
  border-color: var(--os-line);
  border-radius: var(--os-r-lg);
}

.workbench-flow {
  min-width: 0;
  border-radius: var(--os-r-lg);
}

/* 手机上蓝块的按钮占满一行，单手好点。 */
.workbench-first {
  @media (width <= 760px) {
    width: 100%;
  }
}

.workbench-about,
.workbench-links {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s4);
  align-items: center;
}
</style>
