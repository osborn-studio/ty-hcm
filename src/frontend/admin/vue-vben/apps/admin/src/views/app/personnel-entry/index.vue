<script setup lang="ts">
// 图 10 的授权列表。业务抽屉保留查询条件，成功后回读列表。
import type { PaginationQuery } from '#/api';
import type { EntryRow, Filters } from './list';
import type { Directory } from './issue-schema';

import { computed, ref, shallowRef } from 'vue';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { personnelFailure, personnelMessage, personnelPaging, usePersonnel } from '#/api';
import {
  personnelGrid,
  PersonnelList,
  PersonnelQuery,
  PersonnelState,
  PersonnelSteps,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import IssueDrawer from './issue-drawer.vue';
import { entryActions, entryFilters, entryTabs, pageRequest } from './list';
import { columns, filler, label, queryFields, waitingCell } from './presentation';

const props = defineProps<Directory>(); // 授权候选
const selected = shallowRef<{ action: string; row: EntryRow }>(); // 当前办理
const counts = ref<Record<string, string>>({}); // 授权件数
const active = ref(entryTabs()[0]!.key as string); // 默认全部
const failure = ref(''); // 安全错误提示
const abilities = ref<string[]>([]); // 工具栏动作
const api = usePersonnel(clear); // 会话失效统一清理
let sequence = 0; // 丢弃旧请求
let snapshot = ''; // 当前查询快照
let filters: Filters = {}; // 点击搜索后的筛选
const tabs = computed(() =>
  entryTabs(counts.value).map(({ key, name, count }) => ({
    key,
    label: [label(name), count].filter(Boolean).join(' '),
  })),
);
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: personnelGrid<EntryRow>([], load),
});

// 只有服务端授权的全局动作才可见。
async function toolbar(ticket: number) {
  const result = await api.roster.PersonnelCapabilities({});
  if (ticket !== sequence) return;
  abilities.value = (result.items ?? []).flatMap((item) => (item.action ? [item.action] : []));
}

// 换账或失权后不保留上一批数据。
function clear() {
  sequence++;
  selected.value = undefined;
  counts.value = {};
  abilities.value = [];
  snapshot = '';
  filters = {};
  grid.setGridOptions({ columns: [] });
  void grid.grid.remove?.();
}

// 由 VxeGrid 分页代理统一调用。
async function load(query: PaginationQuery) {
  const ticket = ++sequence;
  const paging = personnelPaging(query.paging);
  failure.value = '';
  try {
    const request = pageRequest(filters, active.value, paging, snapshot);
    const [result] = await Promise.all([api.entry.ListPersonnelEntries(request), toolbar(ticket)]);
    if (ticket !== sequence) return { items: [], total: 0 };
    snapshot = result.snapshot ?? '';
    counts.value = result.counts ?? {};
    const items = result.items ?? [];
    grid.setGridOptions({ columns: columns(items) });
    return { items, total: Number(result.total ?? 0) };
  } catch (error) {
    if (ticket === sequence) handleFailure(error, paging.page);
    return { items: [], total: 0 };
  }
}

// 只在翻页期间快照变化时自动回到首页。
function handleFailure(error: unknown, page: number) {
  counts.value = {};
  snapshot = '';
  if (personnelFailure(error) === 409 && page > 1) {
    notification.info({ message: label('refreshed') });
    setTimeout(() => void grid.reload(), 0);
    return;
  }
  failure.value = personnelMessage(error);
}

// 保留页签，重置翻页。
function search(values: Record<string, unknown>) {
  filters = entryFilters(values);
  void grid.reload();
}

// 切换分组时保留已提交的筛选。
function switchTab(key: string) {
  active.value = key;
  void grid.reload();
}

// 后续办理均以本次单据和操作为入口。
function open(action: string, row: EntryRow = {}) {
  selected.value = { action, row };
}
// 发单完成后原列表重查；直接代录进入本人资料页。
function completed(id?: string) {
  selected.value = undefined;
  void grid.reload();
  if (id) open('ENTER', { caseId: id });
}
</script>

<template>
  <PersonnelList :active="active" :tabs="tabs" @update:active="switchTab">
    <template #steps><PersonnelSteps /></template>
    <template #query>
      <PersonnelQuery :schema="queryFields(props.companies ?? [], props.stores ?? [])" @search="search" />
    </template>
    <Grid :table-title="label('title')">
      <template #toolbar-tools>
        <a-space>
          <a-button
            v-if="abilities.includes('entry') && props.companies?.length && props.allowed?.length"
            type="primary"
            @click="open('issue')"
            >{{ label('issue') }}</a-button
          >
          <a-button v-if="abilities.includes('import')" @click="open('import')">{{ label('import') }}</a-button>
        </a-space>
      </template>
      <template #empty>
        <PersonnelState
          :state="failure ? 'failed' : 'empty'"
          :message="failure"
          :empty-text="label('empty')"
          @retry="grid.reload()"
        />
      </template>
      <!-- 按门店与岗位的实际可见性拼接。 -->
      <template #position="{ row }">{{ [row.storeName, row.positionName].filter(Boolean).join(' · ') }}</template>
      <template #progress="{ row }">
        <PersonnelTag :value="row.progress === '改期受阻' ? 'DATE_FAILED' : row.progress" />
      </template>
      <template #waiting="{ row }">
        <a-tag v-if="row.waiting" :color="waitingCell(row.waiting).color">{{
          waitingCell(row.waiting).text
        }}</a-tag>
      </template>
      <template #filledBy="{ row }">
        <div>{{ filler(row.filledBy).name }}</div>
        <span
          v-if="filler(row.filledBy).status"
          :class="
            ['confirmed', 'witnessed'].includes(filler(row.filledBy).status ?? '')
              ? 'text-green-600'
              : 'text-orange-600'
          "
        >
          {{ label(filler(row.filledBy).status ?? '') }}
        </span>
      </template>
      <!-- 每一项来自当前行，前端不分配角色权限。 -->
      <template #actions="{ row }">
        <a-button
          v-for="action in entryActions(row)"
          :key="action"
          type="link"
          size="small"
          :danger="['DELETE', 'CANCEL', 'TERMINATE'].includes(action)"
          @click="open(action, row)"
        >
          {{ label(action) }}
        </a-button>
      </template>
    </Grid>
    <template #overlays>
      <IssueDrawer
        v-if="selected && ['issue', 'EDIT', 'EDIT_JOB'].includes(selected.action)"
        :row="selected.row"
        :directory="props"
        :edit="selected.action === 'EDIT_JOB'"
        @close="selected = undefined"
        @done="completed"
        @view="open('VIEW', { caseId: $event })"
      />
    </template>
  </PersonnelList>
</template>
