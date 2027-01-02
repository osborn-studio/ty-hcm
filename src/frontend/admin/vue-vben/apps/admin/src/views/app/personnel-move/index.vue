<script setup lang="ts">
// 图41异动清单：电脑用表格，手机两三行一条，办理时暂时隐藏清单。
import type { Filters, Row } from './list';

import type { PaginationQuery } from '#/api';

import { computed, ref, shallowRef, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  personnelApi,
  personnelFailure,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { dayText, OsRow, OsState } from '#/components/os';
import { personnelGrid, PersonnelTag } from '#/views/app/personnel/shared';
import {
  routeOwner,
  RowActions,
  say,
  TicketFrame,
  TicketQuery,
  ticketRows,
  TicketState,
  unfinished,
} from '#/views/app/workflow/tickets';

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
const used = shallowRef<Record<string, unknown>>({}); // 筛选区里正在用的条件
const stores = shallowRef(directoryChoices().stores);
const canStart = ref(false); // 后台授权的办理入口
const failure = ref('');
const editing = ref(false);
const initial = ref<string>(); // 不透明行键
const ours = routeOwner(route); // 当前地址是否归这一份页面
const tabs = computed(() =>
  moveTabs(counts.value).map(({ key, name, count }) => ({
    count,
    key,
    label: t(name),
  })),
);
const selected = shallowRef<{ action: string; row: Row }>();
const wanted = ref(false); // 从顶栏「新建」进来，等读到发起资格再打开
let loaded = false; // 已经读到发起资格
let snapshot = ''; // 翻页时带回
let ticket = 0;
const latest = latestList<{ items: Row[]; total: number }>();
const list = ticketRows<Row>(); // 手机清单与表格同一批行
const { busy, pages, rows } = list;
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    ...personnelGrid<Row>([], (q) =>
      list.read(personnelPaging(q.paging), () => latest(() => load(q))),
    ),
    // 整页一起滚动，表格按行数撑高。内容长时换行，不截断。
    align: 'left',
    height: undefined,
    showOverflow: false,
  },
});

// 标题写还有几件要办。没读到或没给数量时只写页面名字。
const heading = computed(() => {
  if (busy.value || failure.value) return t('title');
  if (Object.values(used.value).some(Boolean))
    return say('moves.found', { count: pages.value.total });
  const count = unfinished(moveTabs(counts.value));
  if (count === undefined) return t('title');
  return count ? say('moves.open', { count }) : say('moves.none');
});

// 权限变化时同时销毁列表和编辑上下文。
function clear() {
  selected.value = undefined;
  ticket++;
  list.clear();
  counts.value = {};
  stores.value = [];
  filters.value = {};
  used.value = {};
  canStart.value = editing.value = wanted.value = loaded = false;
  initial.value = undefined;
  snapshot = '';
  // 收回权限和确实没有是两回事，写明是没有权限。
  failure.value = $t('personnel.denied');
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
    loaded = true;
    startWanted();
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
  grid.setGridOptions({ columns: items.length > 0 ? columns(items) : [] });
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
  } else failure.value = personnelMessage(error, 'failed');
}

// 变更筛选或页签时从第一页查询。
function search(values: Record<string, unknown>) {
  used.value = values;
  filters.value = moveFilters(values);
  void grid.reload();
}
function switchTab(key: string) {
  active.value = key;
  void grid.reload();
}

// 地址变化时，别的页面和缓存里的旧页面都不响应。
function here() {
  return route.name === 'PersonnelMove' && ours();
}

// 顶栏「新建」只说明想办理，能不能办以后台给的发起资格为准。
function startWanted() {
  if (!wanted.value || !loaded) return;
  wanted.value = false;
  if (canStart.value) editing.value = true;
}
watch(
  () => route.query.kind,
  (kind) => {
    wanted.value = here() && kind === 'new';
    startWanted();
  },
  { immediate: true },
);

// 详情入口与单独办理共用当前页面。
watch(
  () => route.query.key,
  (key) => {
    if (!here() || typeof key !== 'string') return;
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
  const { caseId, key, kind } = route.query;
  if (key || caseId || kind === 'new')
    void router.replace({ name: 'PersonnelMove' });
}

// 同一行只允许打开本次返回的动作。
function open(action: string, row: Row) {
  if (!actionsFor(row).includes(action)) return;
  if (action === 'QUERY') return refresh();
  selected.value = { action, row };
  editing.value = action === 'EDIT';
}

// 第一稿写成继续填写，删除用红字提醒不能恢复。
function rowActions(row: Row) {
  return actionsFor(row).map((key) => ({
    danger: key === 'DELETE',
    key,
    label: t(key === 'EDIT' && firstDraft(row) ? 'resume' : key),
  }));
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
    if (!here() || typeof id !== 'string') return;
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
    <TicketFrame
      v-show="!editing"
      :active="active"
      :busy="busy"
      :description="failure ? undefined : say('moves.hint')"
      :empty="t('empty')"
      :label="say('moves.label')"
      :message="failure"
      :pages="pages"
      :rows="rows"
      :tabs="tabs"
      :title="heading"
      @retry="grid.reload()"
      @turn="list.turn(grid, $event)"
      @update:active="switchTab"
    >
      <template v-if="canStart" #actions>
        <a-button type="primary" @click="editing = true">
          {{ t('start') }}
        </a-button>
      </template>
      <template #query>
        <TicketQuery
          :key="JSON.stringify(stores)"
          :common="['keyword', 'moveType']"
          :schema="schema(stores)"
          :used="used"
          @search="search"
        />
      </template>
      <Grid>
        <template #loading><OsState kind="loading" /></template>
        <template #empty>
          <TicketState
            v-if="!busy"
            :empty="t('empty')"
            :message="failure"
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
          <RowActions
            spread
            :actions="rowActions(row)"
            :name="row.employeeName"
            @choose="open($event, row)"
          />
        </template>
      </Grid>
      <!-- 手机上第一行写谁办什么，第二行写怎么变，第三行写进度和日期。 -->
      <template #row="{ row }">
        <OsRow>
          {{ row.employeeName || row.content }}
          <PersonnelTag class="ml-2" group="move" :value="row.moveType" />
          <template #meta>
            <span v-if="row.employeeName && row.content" class="basis-full">
              {{ row.content }}
            </span>
            <PersonnelTag :value="row.progress" />
            <span v-if="row.effectiveOn">
              {{ t('effectiveOn') }}
              {{ dayText(row.effectiveOn, row.businessDay ?? '') }}
            </span>
          </template>
          <template #action>
            <RowActions
              :actions="rowActions(row)"
              :name="row.employeeName"
              @choose="open($event, row)"
            />
          </template>
        </OsRow>
      </template>
    </TicketFrame>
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
