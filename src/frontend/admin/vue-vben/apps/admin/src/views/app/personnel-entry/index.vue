<script setup lang="ts">
import type { EntryRow, Filters } from './list';

import type { PaginationQuery } from '#/api';

// 图 10 的授权列表。业务抽屉保留查询条件，成功后回读列表。
import type { Component } from 'vue';
import { computed, defineAsyncComponent, ref, shallowRef } from 'vue';
import { useRoute } from 'vue-router';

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
  PersonnelSteps,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import { companion, verificationAction } from './companion';
import EntryAction from './entry-action.vue';
import EntryDetail from './entry-detail.vue';
import IssueDrawer from './issue-drawer.vue';
import { entryActions, entryFilters, entryTabs, pageRequest } from './list';
import {
  columns,
  filler,
  label,
  queryFields,
  waitingCell,
} from './presentation';
import EntryProxy from './proxy/index.vue';
import Rehire from './rehire/index.vue';
import { directoryChoices } from './scopes';

// 其他任务的页面通过当前目录接入。未交付的页面不挂空弹窗。
const pages = import.meta.glob<Component>(
  ['./*/index.vue', '../workbench/pending/*/index.vue'],
  {
    import: 'default',
  },
);
// 核验卡提供的具名抽屉，独立交付前不创建替身。
const verifyPage = import.meta.glob<Component>('./*/index.ts', {
  import: 'EntryVerifyDrawer',
})['./verify/index.ts'];
const VerifyDrawer = verifyPage ? defineAsyncComponent(verifyPage) : undefined;
const route = useRoute(); // 花名册只传行键
const rehireKey = computed(() =>
  route.name === 'PersonnelEntry' && route.query.kind === 'rehire'
    ? String(route.query.key ?? '')
    : undefined,
);
const scopes = shallowRef(directoryChoices()); // 当前账套已核准的公司和门店
// 发起仅选用本次有可填项的公司门店，筛选区仍保留全部可见范围。
const directory = computed(() => {
  const stores = scopes.value.stores.filter((item) => item.allowed?.length);
  const companies = scopes.value.companies.filter((item) =>
    stores.some((store) => store.company === item.value),
  );
  return { stores, companies };
});
const selected = shallowRef<{ action: string; row: EntryRow }>(); // 当前办理
const detail = shallowRef<EntryRow>(); // 保留发起草稿的同时查看原单
const instance = ref(0); // 每次办理重新创建弹窗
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
  const actions = (result.items ?? []).flatMap((item) =>
    item.action ? [item.action] : [],
  );
  if (ticket !== sequence || !actions.includes('entry'))
    return { actions, choices: directoryChoices() };
  const reply = await api.entry.ListEntryPosts({ scopesOnly: true });
  return { actions, choices: directoryChoices(reply.scopes) };
}

// 换账或失权后不保留上一批数据。
function clear() {
  sequence++;
  detail.value = undefined;
  selected.value = undefined;
  counts.value = {};
  abilities.value = [];
  scopes.value = directoryChoices();
  snapshot = '';
  filters = {};
  grid.setGridOptions({ columns: [] });
  // 移除行不会刷新代理总数，撤权时同时清掉原范围的分页信息。
  const pager = grid.grid.getProxyInfo?.()?.pager;
  if (pager) Object.assign(pager, { currentPage: 1, total: 0 });
  void grid.grid.remove?.();
}

// 根据最新一页数据重建有效列。
function renderPage(
  result: Awaited<ReturnType<typeof api.entry.ListPersonnelEntries>>,
) {
  snapshot = result.snapshot ?? '';
  counts.value = result.counts ?? {};
  const items = result.items ?? [];
  updateProxy(items);
  grid.setGridOptions({ columns: columns(items) });
  return { items, total: Number(result.total ?? 0) };
}

// 发起后列表回读若仍在本页，给代录页带入该单最新可见动作。
function updateProxy(rows: EntryRow[]) {
  const current = selected.value;
  if (current?.action !== 'ENTER' || !current.row.caseId) return;
  const row = rows.find((item) => item.caseId === current.row.caseId);
  if (row) selected.value = { action: current.action, row };
}

// 由 VxeGrid 分页代理统一调用。
async function load(query: PaginationQuery) {
  const ticket = ++sequence;
  const paging = personnelPaging(query.paging);
  failure.value = '';
  try {
    const request = pageRequest(filters, active.value, paging, snapshot);
    const [result, tools] = await Promise.all([
      api.entry.ListPersonnelEntries(request),
      toolbar(ticket),
    ]);
    if (ticket !== sequence) return { items: [], total: 0 };
    // 表格和工具栏同时成功后才切换到这一批授权。
    abilities.value = tools.actions;
    scopes.value = tools.choices;
    return renderPage(result);
  } catch (error) {
    if (ticket === sequence) handleFailure(error, paging.page);
    return { items: [], total: 0 };
  }
}

// 只在翻页期间快照变化时自动回到首页。
function handleFailure(error: unknown, page: number) {
  counts.value = {};
  abilities.value = [];
  grid.setGridOptions({ columns: [] });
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

// 其他卡提供组件，核验与查验分别读取自己的授权投影。
function componentFor(action: string) {
  const name = companion(action);
  if (name === 'verify') return VerifyDrawer;
  const page =
    pages[`./${name}/index.vue`] ??
    pages[`../workbench/pending/${name}/index.vue`];
  return page ? defineAsyncComponent(page) : undefined;
}
const companionPage = computed(() =>
  componentFor(selected.value?.action ?? ''),
);
// 仅显示服务端允许且存在对应入口的操作。
function available(row: EntryRow) {
  return entryActions(row).filter((action) => {
    if (companion(action)) return !!componentFor(action);
    return true;
  });
}
// 后续办理均以本次单据和操作为入口。
function open(action: string, row: EntryRow = {}) {
  instance.value++;
  if (action === 'QUERY') return void grid.query();
  if (action === 'VIEW') {
    detail.value = row;
    return;
  }
  selected.value = { action, row };
}
// 导入完成后按员工入职已有页签重查。
function showWaiting() {
  selected.value = undefined;
  switchTab(entryTabs().find((item) => item.name === 'employee')!.key);
}
// 核验关窗保留原页码，主动更新快照。
function verified() {
  if (companion(selected.value?.action ?? '') !== 'verify') return;
  selected.value = undefined;
  snapshot = '';
  void grid.query();
}

// 核验只传动作和原单定位，不在页面之间复制敏感资料。
function fromVerify(action: string, caseId: string) {
  if (!selected.value) return;
  const next = verificationAction(selected.value.row, action, caseId);
  if (next) open(next.action, next.row);
}

// 完成代录后复用核验页，操作权限仍由详情端点复验。
function reviewed(row: EntryRow) {
  completed();
  if (componentFor('VERIFY')) open('VERIFY', row);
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
      <PersonnelQuery
        :key="JSON.stringify(scopes)"
        :schema="queryFields(scopes.companies, scopes.stores)"
        @search="search"
      />
    </template>
    <Grid :table-title="label('title')">
      <template #toolbar-tools>
        <a-space>
          <a-button
            v-if="abilities.includes('entry') && directory.companies.length > 0"
            type="primary"
            @click="open('issue')"
          >
            {{ label('issue') }}
          </a-button>
          <a-button
            v-if="abilities.includes('import') && componentFor('import')"
            @click="open('import')"
          >
            {{ label('import') }}
          </a-button>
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
      <template #position="{ row }">
        {{ [row.storeName, row.positionName].filter(Boolean).join(' · ') }}
      </template>
      <template #progress="{ row }">
        <a-tag v-if="row.progress === '改期受阻'" color="red">
          {{ label('dateFailed') }}
        </a-tag>
        <PersonnelTag v-else :value="row.progress" />
      </template>
      <template #waiting="{ row }">
        <a-tag v-if="row.waiting" :color="waitingCell(row.waiting).color">
          {{ waitingCell(row.waiting).text }}
        </a-tag>
      </template>
      <template #filledBy="{ row }">
        <div>{{ filler(row.filledBy).name }}</div>
        <span
          v-if="filler(row.filledBy).status"
          :class="
            ['confirmed', 'witnessed'].includes(
              filler(row.filledBy).status ?? '',
            )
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
          v-for="action in available(row)"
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
      <Rehire
        v-if="rehireKey !== undefined && abilities.includes('entry')"
        :key="rehireKey"
        :row-key="rehireKey"
        :directory="directory"
        @done="completed"
      />
      <IssueDrawer
        v-if="
          selected && ['issue', 'EDIT', 'EDIT_JOB'].includes(selected.action)
        "
        :row="selected.row"
        :directory="directory"
        :edit="selected.action === 'EDIT_JOB'"
        @close="selected = undefined"
        @done="completed"
        @view="open('VIEW', { caseId: $event })"
      />
      <EntryProxy
        v-else-if="
          selected &&
          ['ENTER', 'EDIT_PROXY', 'WITNESS'].includes(selected.action)
        "
        :key="instance"
        v-bind="selected"
        @done="completed()"
        @close="selected = undefined"
        @arrange="open('EDIT_JOB', selected.row)"
        @self="open('BY_SELF', selected.row)"
        @verify="reviewed(selected.row)"
      />
      <EntryAction
        v-else-if="
          selected &&
          [
            'CANCEL',
            'PAUSE',
            'TAKE_OVER',
            'WITHDRAW',
            'DELETE',
            'BY_HR',
            'BY_SELF',
            'REFILL',
          ].includes(selected.action)
        "
        :key="instance"
        v-bind="selected"
        @close="selected = undefined"
        @done="completed"
        @refresh="grid.query()"
      />
      <component
        :is="VerifyDrawer"
        v-else-if="
          selected && VerifyDrawer && companion(selected.action) === 'verify'
        "
        :key="instance"
        :case-id="selected.row.caseId"
        @action="fromVerify"
        @done="verified"
      />
      <component
        :is="companionPage"
        v-else-if="selected && companionPage"
        @waiting="showWaiting"
        :key="instance"
        v-bind="selected"
        :case-id="selected.row.caseId"
        @close="selected = undefined"
        @done="completed()"
      />
      <EntryDetail v-if="detail" :row="detail" @close="detail = undefined" />
    </template>
  </PersonnelList>
</template>
