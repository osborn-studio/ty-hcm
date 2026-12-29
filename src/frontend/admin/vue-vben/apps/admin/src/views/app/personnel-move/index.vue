<script setup lang="ts">
// 图41以入职同款表格保留筛选和页签，办理时暂时隐藏列表。
import type { PaginationQuery } from '#/api';
import type { Draft, Employee as Worker } from './intent';
import type { Filters, Row, Kind } from './list';

import { computed, ref, shallowRef, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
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
import Employee from './employee.vue';
import Fields from './fields.vue';
import {
  actionsFor,
  choices,
  firstDraft,
  kinds,
  moveFilters,
  moveTabs,
} from './list';
import { columns, schema, t } from './presentation';

const route = useRoute(); // 名册带入的业务行
const router = useRouter();
const api = usePersonnel(clear);
const counts = shallowRef<Record<string, string>>({}); // 按授权范围计数
const active = ref<string>(moveTabs()[0]!.key);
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
const person = shallowRef<Worker>(); // 本次办理员工
const kind = ref<Kind>();
const day = ref<string>();
const today = ref(''); // 服务端返回的公司日期
const draft = ref<Draft>(); // 仅在当前办理中存在

// 换人清空原稿，不能复用授权或工资。
function select(employee?: Worker, companyDay = '') {
  person.value = employee;
  today.value = companyDay;
  kind.value = undefined;
  draft.value = undefined;
}

// 切换类型销毁无关输入，换日期保留原因。
watch(kind, (value) => {
  const employee = person.value;
  if (!employee || !value) {
    draft.value = undefined;
    return;
  }
  draft.value = {
    employee,
    kind: value,
    day: day.value ?? '',
    today: today.value,
    reason: '',
    company: employee.fields?.company,
    store: employee.fields?.store,
  };
});
watch(day, (value) => {
  if (draft.value) draft.value.day = value ?? '';
});
let snapshot = ''; // 翻页时带回
let ticket = 0;
const latest = latestList<{ items: Row[]; total: number }>();
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: personnelGrid<Row>([], (q) => latest(() => load(q))),
});

// 权限变化时同时销毁列表和编辑上下文。
function clear() {
  select();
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

// 同一次读取取得经办动作和门店名称。
async function tools() {
  const caps = await api.roster.PersonnelCapabilities({});
  const actions = caps.items?.map((item) => item.action) ?? [];
  const allowed = kinds.some((kind) => actions.includes(choices[kind][0]));
  const scopes = allowed
    ? await api.entry.ListEntryPosts({ scopesOnly: true })
    : {};
  return {
    allowed,
    stores: directoryChoices('scopes' in scopes ? scopes.scopes : []).stores,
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
    snapshot = reply.snapshot ?? '';
    counts.value = reply.counts ?? {};
    const items = reply.items ?? [];
    grid.setGridOptions({ columns: columns(items) });
    return { items, total: Number(reply.total ?? 0) };
  } catch (e) {
    if (id === ticket) failed(e, paging.page);
    return { items: [], total: 0 };
  }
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
  select();
  day.value = undefined;
  editing.value = false;
  initial.value = undefined;
  if (route.query.key) void router.replace({ name: 'PersonnelMove' });
}
</script>

<template>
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
        <a-button v-if="canStart" type="primary" @click="editing = true">{{
          t('start')
        }}</a-button>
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
      <template #moveType="{ row }"
        ><PersonnelTag group="move" :value="row.moveType"
      /></template>
      <template #progress="{ row }"
        ><PersonnelTag :value="row.progress"
      /></template>
      <template #actions="{ row }">
        <a-button
          v-for="action in actionsFor(row)"
          :key="action"
          size="small"
          type="link"
          :danger="action === 'DELETE'"
        >
          {{ t(action === 'EDIT' && firstDraft(row) ? 'resume' : action) }}
        </a-button>
      </template>
    </Grid>
  </PersonnelList>
  <Page
    v-if="editing"
    auto-content-height
    content-class="flex flex-col gap-3 overflow-auto"
  >
    <header class="bg-card flex items-center gap-3 rounded-md p-3">
      <a-button type="link" @click="close">‹ {{ t('back') }}</a-button>
      <a-divider type="vertical" /><strong>{{ t('start') }}</strong
      ><PersonnelTag :value="t('draft')" />
    </header>
    <Employee
      v-model:kind="kind"
      v-model:date="day"
      @select="select"
      :initial="initial"
      :regularize="route.query.kind === 'regularize'"
    />
    <Fields v-if="draft" :key="kind" v-model="draft" />
  </Page>
</template>
