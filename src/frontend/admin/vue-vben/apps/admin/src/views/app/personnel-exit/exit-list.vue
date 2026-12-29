<script setup lang="ts">
import type { Filters, Row } from './list';

// 图45按授权查询，保留页签、筛选及列表快照。
import type { PaginationQuery } from '#/api';

import { computed, ref, shallowRef } from 'vue';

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
import {
  personnelGrid,
  PersonnelList,
  PersonnelQuery,
  PersonnelState,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import { latestList } from '../personnel/roster-daily';
import { entryFilters, pageRequest } from '../personnel-entry/list';
import { directoryChoices } from '../personnel-entry/scopes';
import { rowFor } from './detail';
import { actionsFor, exitTabs } from './list';
import { columns, schema, t } from './presentation';
import Situation from './situation.vue';

const emit = defineEmits<{ clear: []; open: [action: string, row?: Row] }>(); // 本页授权操作
const api = usePersonnel(clear); // 清场同步关闭办理
const counts = shallowRef<Record<string, string>>({}); // 本次筛选统计
const active = ref<string>(exitTabs()[0]!.key); // 当前页签
const directory = shallowRef(directoryChoices()); // 公司和门店
const canStart = ref(false); // 发起资格
const failure = ref(''); // 只显示转译后的失败原因
const tabs = computed(() =>
  exitTabs(counts.value).map(({ key, name, count }) => ({
    key,
    label: [t(name), count].filter(Boolean).join(' '),
  })),
);
let filters: Filters = {}; // 已提交的查询
let snapshot = ''; // 当前列表快照
let pageRows: Row[] = [];
let ticket = 0; // 读取顺序
const latest = latestList<{ items: Row[]; total: number }>();
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    ...personnelGrid<Row>([], (q) => latest(() => load(q))),
    // 关联审批要与原截止分行展示，表格级单行省略会覆盖各列设置。
    showOverflow: false,
  },
});

// 换账、撤权、登出清掉目录、表格及办理内容。
function clear() {
  ticket++;
  pageRows = [];
  filters = {};
  directory.value = directoryChoices();
  counts.value = {};
  canStart.value = false;
  snapshot = '';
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
  grid.setGridOptions({ columns: columns(items) });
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
  } else failure.value = personnelMessage(error);
}

// 重新查询时回首页。
function search(values: Record<string, unknown>) {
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
// 结果未知时重新读取整页，不再发起任何命令。
function open(action: string, row: Row) {
  if (action === 'QUERY') return reload();
  emit('open', action, row);
}
defineExpose({ reload });
</script>
<template>
  <PersonnelList :active="active" :tabs="tabs" @update:active="switchTab">
    <template #query>
      <PersonnelQuery
        :key="JSON.stringify(directory)"
        :schema="schema(directory.companies, directory.stores)"
        @search="search"
      />
    </template>
    <Grid :table-title="t('title')">
      <template #toolbar-tools>
        <a-button v-if="canStart" type="primary" @click="emit('open', 'start')">
          {{ t('start') }}
        </a-button>
      </template>
      <template #progress="{ row }">
        <PersonnelTag :value="row.progress" />
      </template>
      <template #exitReason="{ row }">
        {{ row.exitReason && personnelLabel('exitReason', row.exitReason) }}
      </template>
      <template #situation="{ row }"><Situation :row="row" /></template>
      <!-- 操作按当前授权提供，禁止将未识别值作为文案。 -->
      <template #actions="{ row }">
        <a-button
          v-for="action in actionsFor(row)"
          :key="action"
          size="small"
          type="link"
          :danger="action === 'DELETE'"
          @click="open(action, row)"
        >
          {{ t(action) }}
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
    </Grid>
  </PersonnelList>
</template>
