<script lang="ts" setup>
import type { Row } from '../../directory/model';
// 在原目录页内浏览获权节点，详情与树同用一次业务日响应。
import type { IntentKind } from './intent';

import type { OrgTree } from '#/api/composables/enterprise-org';

import { computed, nextTick, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Dropdown, Menu, message, Tag, Tree } from 'ant-design-vue';

import { restoreFocus } from '../../directory/drawer-layer';
import { messages } from '../../directory/locales';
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
  message.success(t('intent.done'));
  emit('reload');
}

// 负责人关闭后回触发按钮；失权移除按钮时回当前组织标题。
function openIntent(kind: IntentKind) {
  intentTrigger = document.activeElement as HTMLElement | null;
  editing.value = kind;
}
function closeIntent() {
  editing.value = undefined;
  void nextTick(() => restoreFocus(intentTrigger, detailTitle.value));
}

const expanded = ref<number[]>([]);
const index = computed(() => new Map(props.all.map((row) => [row.id, row])));
const visible = computed(() => panelTree(props.all, props.rows));
const current = computed(() => index.value.get(selected.value));
const children = computed(() =>
  props.all.filter((row) => row.parentId === selected.value),
);
const parent = computed(() => index.value.get(current.value?.parentId));
const fields = computed(() => [
  'orgCategory',
  'orgBrand',
  ...(props.leaders ? ['orgOwner'] : []),
  'orgPeriod',
]);

// 保留当前获权选择，搜索时展开命中路径。
function expand() {
  expanded.value = props.all.flatMap((row) => (row.id ? [row.id] : []));
}
watch(
  () => props.rows,
  (rows) => {
    selected.value = selectVisible(selected.value ?? props.originId, rows);
    expand();
  },
  { immediate: true },
);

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
  <p
    v-if="limited"
    class="text-muted-foreground mb-3 text-sm"
    data-testid="limited-admin-help"
  >
    {{ t('limitedAdminHelp') }}
  </p>
  <div v-if="current" class="org-split" data-testid="org-browser">
    <aside class="org-nav" :aria-label="t('org')">
      <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
        <strong>{{ t(limited ? 'scope' : 'complete') }}</strong>
        <Button
          size="small"
          type="link"
          data-testid="org-expand"
          @click="expanded.length > 0 ? (expanded = []) : expand()"
        >
          {{ t(expanded.length > 0 ? 'collapse' : 'expand') }}
        </Button>
      </div>
      <Button
        v-if="filtered"
        type="link"
        size="small"
        data-testid="clear-org"
        @click="emit('clear')"
      >
        {{ t('clear') }}
      </Button>
      <Tree
        v-model:expanded-keys="expanded"
        :selected-keys="selected ? [selected] : []"
        :tree-data="visible"
        block-node
        show-line
        @select="(_, event) => choose(Number(event.node.key))"
      >
        <template #title="node">
          <span class="break-words" :data-testid="`org-node-${node.key}`">{{
            node.title
          }}</span>
        </template>
      </Tree>
    </aside>
    <section
      class="org-detail min-w-0"
      aria-live="polite"
      data-testid="org-detail"
    >
      <header class="mb-5 flex flex-wrap items-start gap-3">
        <div class="min-w-0 flex-1">
          <p class="text-muted-foreground mb-1 text-sm" data-testid="org-path">
            {{ current.history?.pathName }}
          </p>
          <h3
            ref="detailTitle"
            class="inline text-xl font-semibold"
            tabindex="-1"
          >
            {{ current.name }}
          </h3>
          <Tag
            :color="current.status === 'ON' ? 'green' : 'default'"
            class="ml-3"
          >
            {{ t(current.status === 'ON' ? 'active' : 'inactive') }}
          </Tag>
        </div>
        <Button
          v-if="review && current.status === 'ON'"
          data-testid="org-review"
          @click="emit('review', current)"
        >
          {{ t('approved') }}
        </Button>
      </header>
      <div
        v-if="review && tree && current.status === 'ON'"
        class="mb-5 flex flex-wrap gap-2"
      >
        <Button
          v-if="current.history?.kind !== 'STALL'"
          type="primary"
          data-testid="org-add"
          @click="editing = 'CREATE'"
        >
          {{ t('intent.CREATE') }}
        </Button>
        <Button data-testid="org-rename" @click="editing = 'RENAME'">
          {{ t('intent.RENAME') }}
        </Button>
        <Button
          v-if="leaders"
          data-testid="org-leader"
          @click="openIntent('LEADER')"
        >
          {{ t('intent.LEADER') }}
        </Button>
        <Dropdown v-if="current.parentId" :trigger="['click']">
          <Button data-testid="org-more">{{ t('intent.more') }} ▾</Button>
          <template #overlay>
            <Menu>
              <Menu.Item key="move" @click="editing = 'MOVE'">
                {{ t('intent.MOVE') }}
              </Menu.Item>
              <Menu.Item key="merge" @click="editing = 'MERGE'">
                {{ t('intent.MERGE') }}
              </Menu.Item>
              <Menu.Item key="disable" danger @click="editing = 'DISABLE'">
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
      <div class="mb-5 rounded-md border px-5 py-4">
        <h4 class="mb-4 font-semibold">{{ t('detail') }}</h4>
        <dl class="grid grid-cols-1 gap-x-5 gap-y-5 sm:grid-cols-2">
          <div>
            <dt>{{ t('code') }}</dt>
            <dd>{{ current.code }}</dd>
          </div>
          <div>
            <dt>{{ t('parent') }}</dt>
            <dd>
              <button
                v-if="parent"
                type="button"
                class="text-primary"
                @click="choose(parent.id)"
              >
                {{ parent.name }}
              </button>
              <span v-else>{{ t(limited ? 'boundary' : 'root') }}</span>
            </dd>
          </div>
          <div v-for="key in fields" :key="key">
            <dt>{{ t(key) }}</dt>
            <dd>
              {{ value(current, key) }}
              <Button
                v-if="
                  key === 'orgOwner' && current.leaderId && !current.leaderName
                "
                size="small"
                type="link"
                data-testid="owner-retry"
                @click="emit('reload')"
              >
                {{ t('retryOwner') }}
              </Button>
            </dd>
          </div>
        </dl>
      </div>
      <section class="mb-4">
        <h4 class="mb-3 font-semibold">{{ t('children') }}</h4>
        <div v-if="children.length > 0" class="flex flex-wrap gap-2">
          <Button
            v-for="child in children"
            :key="child.id"
            class="!h-auto max-w-full !whitespace-normal text-left"
            @click="choose(child.id)"
          >
            {{ child.name }}
          </Button>
        </div>
        <p v-else class="text-muted-foreground text-sm">{{ t('none') }}</p>
      </section>
      <section
        v-if="review && (positionAccess || accountAccess || roleAccess)"
        class="mb-5"
      >
        <h4 class="mb-3 font-semibold">{{ t('linked') }}</h4>
        <div class="flex flex-wrap gap-4">
          <RouterLink
            v-if="positionAccess"
            class="text-primary"
            data-testid="org-positions"
            :to="linked('/app/opm/position')"
          >
            {{ t('positions') }}
          </RouterLink>
          <RouterLink
            v-if="accountAccess"
            class="text-primary"
            data-testid="org-accounts"
            :to="linked('/app/opm/user/list')"
          >
            {{ t('accounts') }}
          </RouterLink>
          <RouterLink
            v-if="roleAccess"
            class="text-primary"
            data-testid="org-grants"
            :to="linked('/app/permission/role')"
          >
            {{ t('grants') }}
          </RouterLink>
        </div>
        <p class="text-muted-foreground mt-2 text-sm">{{ t('explain') }}</p>
      </section>
      <div v-if="!limited" class="border-t pt-4">
        <h4 class="mb-2 font-semibold">{{ t('records') }}</h4>
        <p>
          {{ t('date') }} {{ date }} · {{ current.name }} ·
          {{ value(current, 'orgPeriod') }}
        </p>
        <p class="text-muted-foreground mt-1 text-sm">{{ t('snapshot') }}</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.org-split {
  display: grid;
  grid-template-columns: minmax(15rem, 28%) minmax(0, 1fr);
  gap: 1.5rem;
  height: 100%;
  min-height: 0;
  overflow: auto;
}

.org-nav {
  padding-right: 1rem;
  overflow: auto;
  border-right: 1px solid hsl(var(--border));
}

.org-detail {
  padding-right: 1rem;
  overflow: auto;
  overflow-wrap: anywhere;
}

.org-detail dt {
  margin-bottom: 0.25rem;
  font-size: 0.875rem;
  color: hsl(var(--muted-foreground));
}

.org-detail dd {
  margin: 0;
}

.org-nav :deep(.ant-tree-title) {
  overflow-wrap: anywhere;
  white-space: normal;
}

@media (max-width: 850px) {
  .org-split {
    display: block;
  }

  .org-nav {
    max-height: 38vh;
    padding: 0 0 1rem;
    border-right: 0;
    border-bottom: 1px solid hsl(var(--border));
  }

  .org-detail {
    padding-right: 0;
    margin-top: 1.25rem;
    overflow: visible;
  }
}
</style>
