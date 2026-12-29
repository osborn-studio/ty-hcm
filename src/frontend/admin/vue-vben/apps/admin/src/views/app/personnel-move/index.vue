<script setup lang="ts">
// 图41以入职同款表格保留筛选和页签，办理时暂时隐藏列表。
import type { Filters, Row } from './list';

import type { PaginationQuery } from '#/api';

import { computed, ref, shallowRef, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  personnelApi,
  personnelFailure,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import {
  personnelGrid,
  PersonnelList,
  PersonnelQuery,
  PersonnelState,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import { latestList } from '../personnel/roster-daily';
import { pageRequest } from '../personnel-entry/list';
import { directoryChoices } from '../personnel-entry/scopes';
import Action from './action.vue';
import Editor from './editor.vue';
import {
  actionsFor,
  choices,
  firstDraft,
  kinds,
  moveFilters,
  moveTabs,
} from './list';
import { columns, schema, t } from './presentation';
import { freshRow } from './revision';

const route = useRoute(); // 名册带入的业务行
const router = useRouter();
const api = usePersonnel(clear);
const counts = shallowRef<Record<string, string>>({}); // 按授权范围计数
const active = ref<string>(moveTabs()[0]?.key ?? '');
const filters = shallowRef<Filters>({}); // 已提交筛选
const stores = shallowRef(directoryChoices().stores);
const canStart = ref(false); // 后台授权的办理入口
const failure = ref('');
const editing = ref(false);
const initial = ref<string>(); // 不透明行键
const tabs = computed(() =>
  moveTabs(counts.value).map(({ key, name, count }) => ({
    key,
    label: [t(name), count].filter(Boolean).join(' '),
  })),
);
const selected = shallowRef<{ action: string; row: Row }>();
let snapshot = ''; // 翻页时带回
let ticket = 0;
const latest = latestList<{ items: Row[]; total: number }>();
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: personnelGrid<Row>([], (q) => latest(() => load(q))),
});

// 权限变化时同时销毁列表和编辑上下文。
function clear() {
  selected.value = undefined;
  ticket++;
  counts.value = {};
  stores.value = [];
  filters.value = {};
  canStart.value = editing.value = false;
  initial.value = undefined;
  snapshot = '';
  grid.setGridOptions({ columns: [] });
  void grid.grid.remove?.();
}

// 只读发起资格是可选项。没有发起权时仍须按列表返回的执行权办理。
async function startActions() {
  try {
    const caps = await personnelApi.PersonnelCapabilities();
    return caps.items?.map((item) => item.action) ?? [];
  } catch (error) {
    if (personnelFailure(error) === 403) return [];
    throw error;
  }
}

// 同一次读取取得经办动作和门店名称。
async function tools() {
  const actions = await startActions();
  const allowed = kinds.some((kind) => actions.includes(choices[kind][0]));
  const scopes = allowed
    ? await api.entry.ListEntryPosts({ scopesOnly: true })
    : undefined;
  return {
    allowed,
    stores: directoryChoices(scopes?.scopes).stores,
  };
}

// 仅以最后一次请求渲染有效列。
async function load(query: PaginationQuery) {
  const id = ++ticket;
  const paging = personnelPaging(query.paging);
  failure.value = '';
  try {
    const req = pageRequest(filters.value, active.value, paging, snapshot);
    const [reply, toolbar] = await Promise.all([
      api.move.ListPersonnelMoves(req),
      tools(),
    ]);
    if (id !== ticket) return { items: [], total: 0 };
    canStart.value = toolbar.allowed;
    stores.value = toolbar.stores;
    return renderPage(reply);
  } catch (error) {
    if (id === ticket) failed(error, paging.page);
    return { items: [], total: 0 };
  }
}

// 当前页授权和列设置同批更新。
function renderPage(
  reply: Awaited<ReturnType<typeof api.move.ListPersonnelMoves>>,
) {
  snapshot = reply.snapshot ?? '';
  counts.value = reply.counts ?? {};
  const items = reply.items ?? [];
  grid.setGridOptions({ columns: columns(items) });
  return { items, total: Number(reply.total ?? 0) };
}

// 翻页快照过期才自动回首页。
function failed(error: unknown, page: number) {
  snapshot = '';
  counts.value = {};
  canStart.value = false;
  grid.setGridOptions({ columns: [] });
  if (page > 1 && personnelFailure(error) === 409) {
    notification.info({ message: t('refresh') });
    setTimeout(() => void grid.reload(), 0);
  } else failure.value = personnelMessage(error);
}

// 变更筛选或页签时从第一页查询。
function search(values: Record<string, unknown>) {
  filters.value = moveFilters(values);
  void grid.reload();
}
function switchTab(key: string) {
  active.value = key;
  void grid.reload();
}

// 详情入口与单独办理共用当前页面。
watch(
  () => route.query.key,
  (key) => {
    if (route.name !== 'PersonnelMove' || typeof key !== 'string') return;
    initial.value = key;
    editing.value = true;
  },
  { immediate: true },
);

// 退出办理只清除本页所用的入口参数。
function close() {
  selected.value = undefined;
  editing.value = false;
  initial.value = undefined;
  if (route.query.key || route.query.caseId)
    void router.replace({ name: 'PersonnelMove' });
}

// 同一行只允许打开本次返回的动作。
function open(action: string, row: Row) {
  if (!actionsFor(row).includes(action)) return;
  if (action === 'QUERY') return refresh();
  selected.value = { action, row };
  editing.value = action === 'EDIT';
}

// 从锁期核对切换到原行获准的转请核查。
function verify(action: string) {
  if (selected.value) open(action, selected.value.row);
}

// 完成动作后回读当前条件，不根据弹窗结果变造列表。
function refresh() {
  snapshot = '';
  void grid.query();
}
function completed() {
  close();
  refresh();
}

// 从工作台来的单号也必须与本次名单和原动作核对。
watch(
  () => route.query.caseId,
  async (id) => {
    if (route.name !== 'PersonnelMove' || typeof id !== 'string') return;
    try {
      const row = await freshRow(id, api.move.ListPersonnelMoves);
      if (route.query.caseId !== id) return;
      const action = String(route.query.action ?? 'VIEW');
      open(actionsFor(row).includes(action) ? action : 'VIEW', row);
    } catch (error) {
      notification.warning({ message: personnelMessage(error) });
    }
  },
  { immediate: true },
);
</script>
<template>
  <div class="h-full">
    <!-- 路由清除员工定位时需要单一根节点完成页面切换。 -->
    <PersonnelList
      v-show="!editing"
      :active="active"
      :tabs="tabs"
      @update:active="switchTab"
    >
      <template #query>
        <PersonnelQuery
          :key="JSON.stringify(stores)"
          :schema="schema(stores)"
          @search="search"
        />
      </template>
      <Grid :table-title="t('title')">
        <template #toolbar-tools>
          <a-button v-if="canStart" type="primary" @click="editing = true">
            {{ t('start') }}
          </a-button>
        </template>
        <template #empty>
          <PersonnelState
            :state="failure ? 'failed' : 'empty'"
            :message="failure"
            :empty-text="t('empty')"
            @retry="grid.reload()"
          />
        </template>
        <!-- 类型和状态共用人事词典。 -->
        <template #moveType="{ row }">
          <PersonnelTag group="move" :value="row.moveType" />
        </template>
        <template #progress="{ row }">
          <PersonnelTag :value="row.progress" />
        </template>
        <template #actions="{ row }">
          <a-button
            v-for="action in actionsFor(row)"
            :key="action"
            size="small"
            type="link"
            :danger="action === 'DELETE'"
            @click="open(action, row)"
          >
            {{ t(action === 'EDIT' && firstDraft(row) ? 'resume' : action) }}
          </a-button>
        </template>
      </Grid>
    </PersonnelList>
    <Editor
      v-if="editing"
      :key="initial ?? selected?.row.caseId"
      :row="selected?.row"
      :initial="initial"
      :regularize="route.query.kind === 'regularize'"
      @close="close"
      @refresh="refresh"
      @done="completed"
    />
    <Action
      v-else-if="selected"
      :key="selected.action"
      @verify="verify"
      v-bind="selected"
      @close="close"
      @done="completed"
      @refresh="refresh"
    />
  </div>
</template>
