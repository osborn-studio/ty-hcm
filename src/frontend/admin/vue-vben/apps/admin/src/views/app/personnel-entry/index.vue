<script setup lang="ts">
import type { EntryRow, Filters } from './list';

import type { PaginationQuery } from '#/api';

// 图 10 的授权列表。业务抽屉保留查询条件，成功后回读列表。
import type { Component } from 'vue';
import {
  computed,
  defineAsyncComponent,
  nextTick,
  ref,
  shallowRef,
  useTemplateRef,
} from 'vue';
import { useRoute } from 'vue-router';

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
import {
  personnelGrid,
  PersonnelList,
  PersonnelState,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import OsSegment from '../../../components/os/os-segment.vue';
import OsState from '../../../components/os/os-state.vue';
import OsStatus from '../../../components/os/os-status.vue';
import { companion, verificationAction } from './companion';
import EntryAction from './entry-action.vue';
import EntryDetail from './entry-detail.vue';
import EntryFilters from './entry-filters.vue';
import IssueDrawer from './issue-drawer.vue';
import { entryActions, entryFilters, entryTabs, pageRequest } from './list';
import {
  blockedText,
  columns,
  filler,
  label,
  situationText,
  waitingText,
} from './presentation';
import EntryProxy from './proxy/index.vue';
import Rehire from './rehire/index.vue';
import { directoryChoices } from './scopes';
import { useEntryLink } from './use-entry-link';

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
// 详情平时占满页面。从发起抽屉看原单时改用侧栏，草稿和清单都留着。
const detail = shallowRef<{ drawer: boolean; row: EntryRow }>();
const version = ref(0); // 每读到一次清单加一，详情跟着重读
const epoch = ref(0); // 换账或失权后查询条件重新开始
const root = useTemplateRef<HTMLElement>('root'); // 找回原来的查看按钮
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
    value: key,
    label: [label(name), count].filter(Boolean).join(' '),
  })),
);
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: personnelGrid<EntryRow>([], load),
});

// 有入职权限并且有可填的公司门店，才能发起。
const canIssue = computed(
  () =>
    abilities.value.includes('entry') && directory.value.companies.length > 0,
);
const link = useEntryLink({
  actions: available,
  allowed: () => canIssue.value,
  open,
  reload: () => void grid.reload(),
});

// 发起资格与列表权限独立。只管到岗确认的人没有发起权，仍按列表授权办理原单。
async function startActions() {
  try {
    const caps = await personnelApi.PersonnelCapabilities();
    return caps.items?.flatMap((item) => item.action ?? []) ?? [];
  } catch (error) {
    if (personnelFailure(error) === 403) return [];
    throw error;
  }
}

// 只有服务端授权的全局动作才可见。
async function toolbar(ticket: number) {
  const actions = await startActions();
  if (ticket !== sequence || !actions.includes('entry'))
    return { actions, choices: directoryChoices() };
  const reply = await api.entry.ListEntryPosts({ scopesOnly: true });
  return { actions, choices: directoryChoices(reply.scopes) };
}

// 换账或失权后不保留上一批数据。
function clear() {
  sequence++;
  epoch.value++;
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
  // 没有权限时会先到这里，原因写明，不显示成没有符合条件。
  failure.value = $t('personnel.denied');
}

// 根据最新一页数据重建有效列。
function renderPage(
  result: Awaited<ReturnType<typeof api.entry.ListPersonnelEntries>>,
) {
  snapshot = result.snapshot ?? '';
  counts.value = result.counts ?? {};
  const items = result.items ?? [];
  updateProxy(items);
  syncDetail(items);
  version.value++;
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

// 详情只用刚读到的动作。这张单不在当前页时保留定位，不再给动作。
function syncDetail(rows: EntryRow[]) {
  const current = detail.value;
  if (!current) return;
  const row = rows.find((item) => item.caseId === current.row.caseId);
  detail.value = { ...current, row: row ?? { ...current.row, actions: [] } };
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
    const page = renderPage(result);
    link.arrive(page.items);
    return page;
  } catch (error) {
    if (ticket === sequence) handleFailure(error, paging.page);
    return { items: [], total: 0 };
  }
}

// 只在翻页期间快照变化时自动回到首页。
function handleFailure(error: unknown, page: number) {
  counts.value = {};
  abilities.value = [];
  syncDetail([]);
  grid.setGridOptions({ columns: [] });
  snapshot = '';
  if (personnelFailure(error) === 409 && page > 1) {
    notification.info({ message: label('refreshed') });
    setTimeout(() => void grid.reload(), 0);
    return;
  }
  failure.value = personnelMessage(error, 'failed');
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
    detail.value = { drawer: false, row };
    return;
  }
  selected.value = { action, row };
}

// 发起时发现已有原单，在侧栏里只看不办。
function viewOriginal(caseId: string) {
  detail.value = { drawer: true, row: { caseId } };
}

// 面板都关掉后才去掉地址里的参数，详情还开着时不换页面。
function settle() {
  if (!selected.value && !detail.value) link.leave();
}
function closePanel() {
  selected.value = undefined;
  settle();
}

// 关掉详情后回到原来的查看按钮，这一行不在了就回到页面第一个按钮。
async function closeDetail() {
  const current = detail.value;
  detail.value = undefined;
  settle();
  if (!current || current.drawer) return;
  await nextTick();
  const views = root.value?.querySelectorAll<HTMLElement>('[data-view]') ?? [];
  const button = [...views].find(
    (item) => item.dataset.view === current.row.caseId,
  );
  (button ?? root.value?.querySelector('button'))?.focus();
}
// 导入完成后按员工入职已有页签重查。
function showWaiting() {
  closePanel();
  switchTab(entryTabs().find((item) => item.name === 'employee')!.key);
}
// 核验关窗保留原页码，主动更新快照。
function verified() {
  if (companion(selected.value?.action ?? '') !== 'verify') return;
  closePanel();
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
  if (!componentFor('VERIFY')) return completed();
  void grid.reload();
  open('VERIFY', row);
}
// 发单完成后原列表重查；直接代录进入本人资料页。
function completed(id?: string) {
  selected.value = undefined;
  void grid.reload();
  if (id) open('ENTER', { caseId: id });
  else settle();
}
</script>

<template>
  <div ref="root" class="h-full">
    <!-- 详情和清单是同一个页面的两种样子，路由过渡只认一个根，根外面不放注释。 -->
    <PersonnelList v-show="!detail || detail.drawer" :title="label('title')">
      <!-- 发起是这一页唯一的主按钮。 -->
      <template #actions>
        <a-button
          v-if="abilities.includes('import') && componentFor('import')"
          @click="open('import')"
        >
          {{ label('import') }}
        </a-button>
        <a-button v-if="canIssue" type="primary" @click="open('issue')">
          {{ label('issue') }}
        </a-button>
      </template>
      <template #query>
        <EntryFilters
          :key="epoch"
          :companies="scopes.companies"
          :stores="scopes.stores"
          @search="search"
        />
      </template>
      <Grid class="entry-grid" :table-title="label('title')">
        <!-- 分段状态和表格工具排在同一行，传了标题这个位置才会画出来。 -->
        <template #table-title>
          <OsSegment
            :label="$t('personnel.tabsLabel')"
            :model-value="active"
            :options="tabs"
            @update:model-value="switchTab"
          />
        </template>
        <template #loading><OsState kind="loading" /></template>
        <template #empty>
          <PersonnelState
            :state="failure ? 'failed' : 'empty'"
            :message="failure"
            :empty-text="label('empty')"
            @retry="grid.reload()"
          />
        </template>
        <template #employeeName="{ row }">
          <strong v-if="row.employeeName">{{ row.employeeName }}</strong>
          <span v-if="row.relationName" class="entry-more">
            {{ row.relationName }}
          </span>
        </template>
        <!-- 按门店与岗位的实际可见性拼接。 -->
        <template #position="{ row }">
          {{ [row.storeName, row.positionName].filter(Boolean).join(' · ') }}
        </template>
        <template #effectiveOn="{ row }">
          {{ row.effectiveOn || $t('osEntry.list.none') }}
        </template>
        <template #progress="{ row }">
          <OsStatus v-if="blockedText(row.progress)" kind="bad">
            {{ blockedText(row.progress) }}
          </OsStatus>
          <PersonnelTag v-else :value="row.progress" />
          <span v-if="waitingText(row.waiting)" class="entry-more">
            {{ waitingText(row.waiting) }}
          </span>
        </template>
        <template #situation="{ row }">
          {{ situationText(row.situation) }}
        </template>
        <!-- 谁填的资料、本人确认到哪一步、谁经办，各按自己的权限显示。 -->
        <template #filledBy="{ row }">
          <span v-if="row.filledBy">{{ filler(row.filledBy).name }}</span>
          <OsStatus
            v-if="filler(row.filledBy).status"
            class="entry-more"
            :kind="filler(row.filledBy).status?.kind"
          >
            {{ label(filler(row.filledBy).status?.key ?? '') }}
          </OsStatus>
          <span v-if="row.owner" class="entry-more">
            {{ $t('osEntry.list.owner', { name: row.owner }) }}
          </span>
        </template>
        <!-- 每一项来自当前行，前端不分配角色权限。 -->
        <template #actions="{ row }">
          <a-button
            v-for="action in available(row)"
            :key="action"
            :data-view="action === 'VIEW' ? row.caseId : undefined"
            type="link"
            size="small"
            :danger="['DELETE', 'CANCEL', 'TERMINATE'].includes(action)"
            @click="open(action, row)"
          >
            {{ label(action) }}
          </a-button>
        </template>
      </Grid>
    </PersonnelList>
    <Rehire
      v-if="rehireKey !== undefined && abilities.includes('entry')"
      :key="rehireKey"
      :row-key="rehireKey"
      :directory="directory"
      @done="completed"
    />
    <IssueDrawer
      v-if="selected && ['issue', 'EDIT', 'EDIT_JOB'].includes(selected.action)"
      :row="selected.row"
      :directory="directory"
      :edit="selected.action === 'EDIT_JOB'"
      @close="closePanel"
      @done="completed"
      @view="viewOriginal"
    />
    <EntryProxy
      v-else-if="
        selected && ['ENTER', 'EDIT_PROXY', 'WITNESS'].includes(selected.action)
      "
      :key="instance"
      v-bind="selected"
      @done="completed()"
      @close="closePanel"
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
      @close="closePanel"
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
      @close="closePanel"
      @done="completed()"
    />
    <EntryDetail
      v-if="detail"
      :key="detail.row.caseId"
      :allow="detail.drawer ? () => [] : available"
      :drawer="detail.drawer"
      :row="detail.row"
      :version="version"
      @act="open"
      @close="closeDetail"
    />
  </div>
</template>

<style scoped>
/* 分段状态放不下时自己横向滑，不把页面撑宽。 */
.entry-grid :deep(.vxe-buttons--wrapper) {
  flex: 1 1 0;
  min-width: 0;
}

/* 一格里的第二项另起一行，手机上跟在后面。 */
.entry-more {
  display: block;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    display: inline;
    margin-inline-start: var(--os-s2);
    font-weight: var(--os-w-normal);
  }
}

/* 状态的图形和文字要排在同一行。 */
.entry-more.os-status {
  display: flex;
}

.entry-more.os-status-bad {
  color: var(--os-bad);
}
</style>
