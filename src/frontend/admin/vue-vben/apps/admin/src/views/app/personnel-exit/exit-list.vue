<script setup lang="ts">
import type { Filters, Row } from './list';

// 图45离职清单：电脑用表格，手机两三行一条，保留页签、筛选及列表快照。
import type { PaginationQuery } from '#/api';

import { computed, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  personnelApi,
  personnelFailure,
  personnelLabel,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { dayText, OsRow, OsState } from '#/components/os';
import { personnelGrid, PersonnelTag } from '#/views/app/personnel/shared';
import {
  DueMark,
  RowActions,
  say,
  TicketFrame,
  TicketQuery,
  ticketRows,
  TicketState,
  unfinished,
} from '#/views/app/workflow/tickets';

import { latestList } from '../personnel/roster-daily';
import { entryFilters, pageRequest } from '../personnel-entry/list';
import { directoryChoices } from '../personnel-entry/scopes';
import { rowFor } from './detail';
import { actionsFor, exitTabs } from './list';
import { columns, schema, t } from './presentation';
import { dueDay } from './progress';
import Situation from './situation.vue';

const emit = defineEmits<{ clear: []; open: [action: string, row?: Row] }>(); // 本页授权操作
const api = usePersonnel(clear); // 清场同步关闭办理
const counts = shallowRef<Record<string, string>>({}); // 本次筛选统计
const active = ref<string>(exitTabs()[0]!.key); // 当前页签
const directory = shallowRef(directoryChoices()); // 公司和门店
const canStart = ref(false); // 发起资格
const failure = ref(''); // 只显示转译后的失败原因
const used = shallowRef<Record<string, unknown>>({}); // 筛选区里正在用的条件
const tabs = computed(() =>
  exitTabs(counts.value).map(({ key, name, count }) => ({
    count,
    key,
    label: t(name),
  })),
);
let filters: Filters = {}; // 已提交的查询
let snapshot = ''; // 当前列表快照
let pageRows: Row[] = [];
let ticket = 0; // 读取顺序
const latest = latestList<{ items: Row[]; total: number }>();
const list = ticketRows<Row>(); // 手机清单与表格同一批行
const { busy, pages, rows } = list;
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    ...personnelGrid<Row>([], (q) =>
      list.read(personnelPaging(q.paging), () => latest(() => load(q))),
    ),
    // 整页一起滚动，表格按行数撑高。
    align: 'left',
    height: undefined,
    // 关联审批要与原截止分行展示，表格级单行省略会覆盖各列设置。
    showOverflow: false,
  },
});

// 标题写还有几件要办。没读到或没给数量时只写页面名字。
const heading = computed(() => {
  if (busy.value || failure.value) return t('title');
  if (Object.values(used.value).some(Boolean))
    return say('exits.found', { count: pages.value.total });
  const count = unfinished(exitTabs(counts.value));
  if (count === undefined) return t('title');
  return count ? say('exits.open', { count }) : say('exits.none');
});

// 换账、撤权、登出清掉目录、表格及办理内容。
function clear() {
  ticket++;
  list.clear();
  pageRows = [];
  filters = {};
  used.value = {};
  directory.value = directoryChoices();
  counts.value = {};
  canStart.value = false;
  snapshot = '';
  // 收回权限和确实没有是两回事，写明是没有权限。
  failure.value = $t('personnel.denied');
  grid.setGridOptions({ columns: [] });
  void grid.grid.remove?.();
  emit('clear');
}

// 公司和门店随离职列表响应提供，不额外请求入职目录。
type ExitPage = {
  scopes?: Parameters<typeof directoryChoices>[0]; // 原列表授权目录
} & Awaited<ReturnType<typeof api.exit.ListPersonnelExits>>;

// 行、计数与快照均来自同一次读取。
function render(reply: ExitPage) {
  directory.value = directoryChoices(reply.scopes);
  snapshot = reply.snapshot ?? '';
  counts.value = reply.counts ?? {};
  const items = (reply.items ?? []).map((x) => rowFor(x));
  pageRows = items;
  grid.setGridOptions({ columns: items.length > 0 ? columns(items) : [] });
  return { items, total: Number(reply.total ?? 0) };
}

// 发起资格与列表权限独立。缺少发起资格时仍按列表授权处理原单。
async function startActions() {
  try {
    const caps = await personnelApi.PersonnelCapabilities();
    return caps.items?.map((item) => item.action) ?? [];
  } catch (error) {
    if (personnelFailure(error) === 403) return [];
    throw error;
  }
}

// 同页的数据、计数和授权一起切换。
async function load(query: PaginationQuery) {
  const id = ++ticket;
  const paging = personnelPaging(query.paging);
  failure.value = '';
  try {
    const request = pageRequest(filters, active.value, paging, snapshot);
    const [reply, tools] = await Promise.all([
      api.exit.ListPersonnelExits(request),
      startActions(),
    ]);
    if (id !== ticket) return { items: [], total: 0 };
    canStart.value = tools.includes('exit');
    return render(reply);
  } catch (error) {
    if (id === ticket) failed(error, paging.page);
    return { items: [], total: 0 };
  }
}

// 过期快照自动回首页，其他错误保留查询供重试。
function failed(error: unknown, page: number) {
  snapshot = '';
  pageRows = [];
  counts.value = {};
  canStart.value = false;
  grid.setGridOptions({ columns: [] });
  if (page > 1 && personnelFailure(error) === 409) {
    notification.info({ message: t('refresh') });
    setTimeout(() => void grid.reload(), 0);
  } else failure.value = personnelMessage(error, 'failed');
}

// 重新查询时回首页。
function search(values: Record<string, unknown>) {
  used.value = values;
  filters = entryFilters(values);
  void grid.reload();
}

// 切换进度保留筛选。
function switchTab(key: string) {
  active.value = key;
  void grid.reload();
}

// 办理成功后由原列表重新核对快照。
async function reload() {
  snapshot = '';
  pageRows = [];
  await grid.query();
  return pageRows;
}
// 操作按当前授权提供，不把未识别的值当成文字。
function rowActions(row: Row) {
  return actionsFor(row).map((key) => ({
    danger: key === 'DELETE',
    key,
    label: t(key),
  }));
}
// 结果未知时重新读取整页，不再发起任何命令。
function open(action: string, row: Row) {
  if (action === 'QUERY') return reload();
  emit('open', action, row);
}
defineExpose({ reload });
</script>
<template>
  <TicketFrame
    :active="active"
    :busy="busy"
    :description="failure ? undefined : say('exits.hint')"
    :empty="t('empty')"
    :label="say('exits.label')"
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
      <a-button type="primary" @click="emit('open', 'start')">
        {{ t('start') }}
      </a-button>
    </template>
    <template #query>
      <TicketQuery
        :key="JSON.stringify(directory)"
        :common="['keyword', 'dates']"
        :schema="schema(directory.companies, directory.stores)"
        :used="used"
        @search="search"
      />
    </template>
    <Grid>
      <template #progress="{ row }">
        <PersonnelTag :value="row.progress" />
      </template>
      <template #exitReason="{ row }">
        {{ row.exitReason && personnelLabel('exitReason', row.exitReason) }}
      </template>
      <!-- 日期保留完整写法，下面提醒还剩几天或过了几天。 -->
      <template #effectiveOn="{ row }">
        <span class="block">{{ row.effectiveOn }}</span>
        <DueMark :day="dueDay(row)" :today="row.today" />
      </template>
      <template #situation="{ row }"><Situation :row="row" /></template>
      <template #actions="{ row }">
        <RowActions
          spread
          :actions="rowActions(row)"
          :name="row.employeeName"
          @choose="open($event, row)"
        />
      </template>
      <template #loading><OsState kind="loading" /></template>
      <template #empty>
        <TicketState
          v-if="!busy"
          :empty="t('empty')"
          :message="failure"
          @retry="grid.reload()"
        />
      </template>
    </Grid>
    <!-- 手机上第一行写谁，第二行写最后工作日，第三行写进度和交接。 -->
    <template #row="{ row }">
      <OsRow>
        {{ row.employeeName || row.staffNo }}
        <span v-if="row.storeName" class="exit-place">
          {{ [row.storeName, row.positionName].filter(Boolean).join(' · ') }}
        </span>
        <template #meta>
          <span v-if="row.effectiveOn">
            {{ t('effectiveOn') }}
            {{ dayText(row.effectiveOn, row.today ?? '') }}
          </span>
          <DueMark :day="dueDay(row)" :today="row.today" />
          <PersonnelTag :value="row.progress" />
          <span v-if="row.handover">
            {{ [t('handover'), row.handover].join(' ') }}
          </span>
          <Situation class="basis-full" :row="row" />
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
</template>
<style scoped>
/* 门店和岗位跟在姓名后面，用次要文字。 */
.exit-place {
  margin-left: var(--os-s2);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
}
</style>
