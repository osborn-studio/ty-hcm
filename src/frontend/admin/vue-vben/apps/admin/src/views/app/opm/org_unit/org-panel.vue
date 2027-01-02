<script lang="ts" setup>
import type { Row } from '../../directory/model';
// 在原目录页内浏览获权节点，详情与树同用一次业务日响应。
import type { IntentKind } from './intent';

import type { OrgTree } from '#/api/composables/enterprise-org';

import { computed, nextTick, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Dropdown, Menu } from 'ant-design-vue';

import {
  OsCard,
  OsFacts,
  OsStatus,
  OsTimeline,
  showToast,
} from '#/components/os';

import { restoreFocus } from '../../directory/drawer-layer';
import { messages } from '../../directory/locales';
import OrgPicker from '../../directory/org-picker.vue';
import { branchKeys } from '../../directory/tree-rows';
import { useWords } from '../../directory/words';
import { historyCell } from './history';
import IntentDrawer from './intent-drawer.vue';
import { intentLabels } from './intent-labels';
import { panelLabels } from './panel-labels';
import { panelTree, selectVisible } from './panel-tree';

const props = defineProps<{
  accountAccess?: boolean;
  all: Row[];
  date?: string;
  filtered: boolean;
  leaders: boolean;
  limited: boolean;
  originId?: number;
  positionAccess?: boolean;
  review: boolean;
  roleAccess?: boolean;
  rows: Row[];
  search?: string;
  tree?: OrgTree;
}>();
const emit = defineEmits<{ clear: []; reload: []; review: [row: Row] }>();
const { t, locale } = useI18n({
  messages: {
    'zh-CN': {
      ...messages['zh-CN'],
      ...panelLabels['zh-CN'],
      intent: intentLabels['zh-CN'],
    },
    'en-US': {
      ...messages['en-US'],
      ...panelLabels['en-US'],
      intent: intentLabels['en-US'],
    },
  },
  useScope: 'local',
});

const w = useWords();
const selected = ref<number>();
const editing = ref<IntentKind>();
const detailTitle = ref<HTMLElement>();
let intentTrigger: HTMLElement | null = null;
watch(
  [selected, () => props.tree, () => props.review, () => props.leaders],
  () => {
    // 撤权或换树时不允许通过确认层恢复已失效的草稿。
    if (editing.value) closeIntent();
  },
);
function saved() {
  closeIntent();
  showToast(t('intent.done'));
  emit('reload');
}

// 关闭后回触发按钮。按钮因失权或菜单收起看不见时，回当前组织标题。
function openIntent(kind: IntentKind) {
  intentTrigger = document.activeElement as HTMLElement | null;
  editing.value = kind;
}
function closeIntent() {
  editing.value = undefined;
  void nextTick(() => restoreFocus(intentTrigger, detailTitle.value));
}

// 树的展开、当前组织和它的上下级都从已获权的清单里取。
const expanded = ref<number[]>([]);
const index = computed(() => new Map(props.all.map((row) => [row.id, row])));
const visible = computed(() => panelTree(props.all, props.rows));
const current = computed(() => index.value.get(selected.value));
const children = computed(() =>
  props.all.filter((row) => row.parentId === selected.value),
);
const parent = computed(() => index.value.get(current.value?.parentId));
// 资料栏。上级和负责人要带链接或重试，用插槽写。
const facts = computed(() => {
  const row = current.value;
  if (!row) return [];
  const keys = [
    'orgCategory',
    'orgBrand',
    ...(props.leaders ? ['orgOwner'] : []),
    'orgPeriod',
  ];
  return [
    { key: 'code', label: t('code'), value: row.code },
    { key: 'parent', label: t('parent') },
    ...keys.map((key) => ({ key, label: t(key), value: value(row, key) })),
  ];
});
// 本次读到的只有所看日期那一段，其他日期要换业务日再看。
const periods = computed(() => {
  const row = current.value;
  return row
    ? [
        {
          key: 'now',
          note: `${t('date')} ${props.date}`,
          text: `${row.name} · ${value(row, 'orgPeriod')}`,
          time: row.history?.from || w('unread'),
        },
      ]
    : [];
});

// 保留当前获权选择。换了一批组织，树会自己全部展开。
watch(
  () => props.rows,
  (rows) => {
    selected.value = selectVisible(selected.value ?? props.originId, rows);
  },
  { immediate: true },
);
function fold() {
  expanded.value = expanded.value.length > 0 ? [] : branchKeys(visible.value);
}

// 仅携带当前选中组织标识，筛选文字留在本次浏览器历史。
function linked(path: string) {
  return {
    path,
    query: { fromOrg: String(current.value?.id) },
    state: { orgSearch: props.search ?? '' },
  };
}
// 只能选择当前快照中已有的稳定节点。
function choose(id?: number) {
  if (id && index.value.has(id)) selected.value = id;
}
function value(row: Row, key: string) {
  return historyCell(row, key, t, {
    locale: locale?.value,
    limited: props.limited,
  });
}
</script>

<template>
  <p v-if="limited" class="org-help" data-testid="limited-admin-help">
    {{ t('limitedAdminHelp') }}
  </p>
  <div v-if="current" class="org-split" data-testid="org-browser">
    <aside class="org-nav" :aria-label="t('org')">
      <OrgPicker
        v-model:open="expanded"
        :current="current.name"
        :label="t(limited ? 'scope' : 'complete')"
        :nodes="visible"
        phone-only
        prefix="org-node"
        :selected="selected"
        @select="choose"
      >
        <div class="org-nav-head">
          <strong>{{ t(limited ? 'scope' : 'complete') }}</strong>
          <Button
            v-if="filtered"
            type="link"
            size="small"
            data-testid="clear-org"
            @click="emit('clear')"
          >
            {{ t('clear') }}
          </Button>
          <Button
            size="small"
            type="link"
            data-testid="org-expand"
            @click="fold"
          >
            {{ t(expanded.length > 0 ? 'collapse' : 'expand') }}
          </Button>
        </div>
      </OrgPicker>
    </aside>
    <section class="org-detail" aria-live="polite" data-testid="org-detail">
      <header>
        <div class="org-name">
          <p data-testid="org-path">{{ current.history?.pathName }}</p>
          <h2 ref="detailTitle" tabindex="-1">{{ current.name }}</h2>
          <OsStatus :kind="current.status === 'ON' ? 'good' : 'note'">
            {{ t(current.status === 'ON' ? 'active' : 'inactive') }}
          </OsStatus>
        </div>
        <Button
          v-if="review && current.status === 'ON'"
          data-testid="org-review"
          @click="emit('review', current)"
        >
          {{ t('approved') }}
        </Button>
      </header>
      <!-- 只有企业当天、启用的组织才能办理变更。 -->
      <div v-if="review && tree && current.status === 'ON'" class="org-actions">
        <Button
          v-if="current.history?.kind !== 'STALL'"
          type="primary"
          data-testid="org-add"
          @click="openIntent('CREATE')"
        >
          {{ t('intent.CREATE') }}
        </Button>
        <Button data-testid="org-rename" @click="openIntent('RENAME')">
          {{ t('intent.RENAME') }}
        </Button>
        <Button
          v-if="leaders"
          data-testid="org-leader"
          @click="openIntent('LEADER')"
        >
          {{ t('intent.LEADER') }}
        </Button>
        <!-- 调整上级、合并和停用不常用，收在更多操作里。 -->
        <Dropdown v-if="current.parentId" :trigger="['click']">
          <Button data-testid="org-more">{{ t('intent.more') }} ▾</Button>
          <template #overlay>
            <Menu>
              <Menu.Item key="move" @click="openIntent('MOVE')">
                {{ t('intent.MOVE') }}
              </Menu.Item>
              <Menu.Item key="merge" @click="openIntent('MERGE')">
                {{ t('intent.MERGE') }}
              </Menu.Item>
              <Menu.Item key="disable" @click="openIntent('DISABLE')">
                {{ t('intent.DISABLE') }}
              </Menu.Item>
            </Menu>
          </template>
        </Dropdown>
        <IntentDrawer
          v-if="editing"
          :kind="editing"
          :row="current"
          :all="all"
          :leaders="leaders"
          :tree="tree"
          @close="closeIntent"
          @saved="saved"
        />
      </div>
      <OsCard :title="t('detail')">
        <OsFacts :rows="facts">
          <template #parent>
            <button
              v-if="parent"
              type="button"
              class="org-link"
              @click="choose(parent.id)"
            >
              {{ parent.name }}
            </button>
            <span v-else>{{ t(limited ? 'boundary' : 'root') }}</span>
          </template>
          <template #orgOwner="{ row }">
            {{ row.value }}
            <Button
              v-if="current.leaderId && !current.leaderName"
              size="small"
              type="link"
              data-testid="owner-retry"
              @click="emit('reload')"
            >
              {{ t('retryOwner') }}
            </Button>
          </template>
        </OsFacts>
      </OsCard>
      <OsCard
        :count="
          children.length > 0
            ? w('panel.childCount', { n: children.length })
            : undefined
        "
        :title="t('children')"
      >
        <div v-if="children.length > 0" class="org-children">
          <Button
            v-for="child in children"
            :key="child.id"
            @click="choose(child.id)"
          >
            {{ child.name }}
          </Button>
        </div>
        <p v-else class="org-help">{{ t('none') }}</p>
      </OsCard>
      <OsCard
        v-if="review && (positionAccess || accountAccess || roleAccess)"
        :title="t('linked')"
      >
        <div class="org-links">
          <RouterLink
            v-if="positionAccess"
            class="org-link"
            data-testid="org-positions"
            :to="linked('/app/opm/position')"
          >
            {{ t('positions') }}
          </RouterLink>
          <RouterLink
            v-if="accountAccess"
            class="org-link"
            data-testid="org-accounts"
            :to="linked('/app/opm/user/list')"
          >
            {{ t('accounts') }}
          </RouterLink>
          <RouterLink
            v-if="roleAccess"
            class="org-link"
            data-testid="org-grants"
            :to="linked('/app/permission/role')"
          >
            {{ t('grants') }}
          </RouterLink>
        </div>
        <p class="org-help">{{ t('explain') }}</p>
      </OsCard>
      <OsCard v-if="!limited" :title="t('records')">
        <OsTimeline :label="t('records')" :rows="periods" />
        <p class="org-help">{{ t('snapshot') }}</p>
      </OsCard>
    </section>
  </div>
</template>

<style scoped>
/* 左边组织树，右边详情。手机上树收成一个按钮，排到详情上面。 */
.org-split {
  display: grid;
  grid-template-columns: 280px minmax(0, 1fr);
  gap: 20px;
  align-items: start;

  @media (width <= 1180px) {
    grid-template-columns: 220px minmax(0, 1fr);
    gap: var(--os-s4);
  }

  @media (width <= 760px) {
    grid-template-columns: minmax(0, 1fr);
  }
}

/* 树的标题和展开收起排一行。 */
.org-nav-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1);
  align-items: center;
  margin-bottom: var(--os-s1);

  & > strong {
    flex: 1;
    min-width: 0;
    padding-left: var(--os-s2);
  }
}

/* 详情里每一块一张卡，从上往下排。 */
.org-detail {
  display: grid;
  gap: var(--os-s4);
  min-width: 0;
  overflow-wrap: anywhere;
}

.org-detail > header {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s3);
  align-items: flex-start;
}

/* 详情很宽时资料排两列，免得名称和内容隔得太远。 */
.org-detail :deep(.os-facts) {
  @media (width > 1180px) {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0 40px;
  }
}

/* 路径一行，名称和状态一行。 */
.org-name {
  display: flex;
  flex: 1;
  flex-wrap: wrap;
  gap: 0 var(--os-s3);
  align-items: center;
  min-width: 0;

  & > p {
    flex-basis: 100%;
    margin: 0;
    font-size: var(--os-t-sm);
    color: var(--os-ink-2);
  }

  & > h2 {
    margin: 0;
    font-size: var(--os-t-lg);
    font-weight: var(--os-w-bold);
    line-height: var(--os-lh-tight);
  }
}

.org-actions,
.org-children {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

/* 名字长的组织换行，不撑宽页面。 */
.org-children > :deep(.ant-btn) {
  max-width: 100%;
  height: auto;
  min-height: var(--os-ctl);
  text-align: left;
  white-space: normal;
}

/* 关联页面的链接，手机上加高到够手指点。 */
.org-links {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--os-s5);
}

.org-link {
  display: inline-flex;
  align-items: center;
  min-height: 28px;
  color: var(--os-action);

  @media (width <= 760px) {
    min-height: 44px;
  }

  &:hover {
    text-decoration: underline;
  }
}

.org-help {
  margin: 0 0 var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
