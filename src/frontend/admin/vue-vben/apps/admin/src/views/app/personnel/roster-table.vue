<script setup lang="ts">
import type {
  DailyForm,
  DailyQuery,
  DailyResult,
  DailyRow,
} from './roster-daily';

// 员工清单保留列表和滚动位置，办理、详情和导出独立打开。
import type { PaginationQuery } from '#/api';

import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { $t } from '@vben/locales';

import { useMediaQuery, useWindowSize } from '@vueuse/core';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { personnelFailure, personnelPaging, usePersonnel } from '#/api';
import { OsPage, OsSegment, OsState } from '#/components/os';
import { onAsked, takeAsked } from '#/layouts/shell/asked';

import DetailDrawer from './detail-drawer.vue';
import ExportDrawer from './export-drawer.vue';
import Opening from './opening/index.vue';
import RosterBadge from './roster-badge.vue';
import RosterBlank from './roster-blank.vue';
import { rememberDaily } from './roster-context';
import {
  dailyColumns,
  dailyFilters,
  dailyOptions,
  dailyPage,
  dailyRequest,
  dailySession,
  dailyTabs,
  dayQuery,
  entryTarget,
  latestList,
  rosterExpiry,
  screenValue,
  visibleActions,
} from './roster-daily';
import RosterFilters from './roster-filters.vue';
import RosterList from './roster-list.vue';
import { progressMark, statusMark } from './roster-mark';
import RosterPerson from './roster-person.vue';
import { rosterTarget } from './roster-routes';
import { personnelGrid } from './shared';

import './roster-look.css';

// 业务文案与字段值分开，技术枚举永不直接上屏。
const t = (key: string) => $t(`personnelRoster.${key}`);
const route = useRoute(); // 在职录入在名册内办理
const router = useRouter();
const tab = ref('ACTIVE'); // 当前分段
const tabs = dailyTabs.map((value) => ({ label: t(value), value })); // 分段名称
const here = '/app/personnel'; // 顶栏查找按这个地址把文字交过来
const wanted = takeAsked(here); // 第一次打开时要找的姓名或工号
const filters = shallowRef<DailyForm>(wanted ? { search: wanted } : {}); // 上一次提交的查询条件
const query = shallowRef<DailyQuery>({}); // 同一笔查询的快照与页码
const today = ref<string>(); // 服务端未指定日期时的公司当天
const total = ref(0); // 后端按人去重的总数
const actions = ref<string[]>([]); // 服务端可办动作
const failure = ref<'' | 'changed' | 'denied' | 'failed'>(''); // 没读到、名单变化和没权限分开
const loading = ref(true); // 手机清单没有表格自带的等待提示
const rows = shallowRef<DailyRow[]>([]); // 当前页，与表格是同一份
const turned = ref({ page: 1, size: 20 }); // 当前页码，手机翻页用
const phone = useMediaQuery('(max-width: 760px)'); // 手机改用清单
const { height } = useWindowSize(); // 表格按屏幕高度留出表头和翻页
const selected = shallowRef<DailyQuery>(); // 当前详情
const exporter = ref<InstanceType<typeof ExportDrawer>>(); // 导出面板
const form = ref<InstanceType<typeof RosterFilters>>(); // 查询区
const session = dailySession();
const expiry = rosterExpiry(clear); // 授权截止提醒
const { roster } = usePersonnel(clear);
const options = ref<Record<string, { label: string; value: string }[]>>({}); // 后端提供的获权筛选项
const allowed = ref<string[]>([]); // 本次允许导出的字段
// 旧分页请求不得覆盖最新名单。
const latest = latestList<{ items: DailyRow[]; total: number }>();
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    ...personnelGrid<DailyRow>([], (page) => latest(() => load(page))),
    align: 'left',
    height: undefined,
    maxHeight: tableHeight(),
    rowConfig: { height: 56, isHover: true },
    stripe: false,
  },
});
// 窗口高度变化时重算，表头和翻页一直看得到。
watch(height, () => grid.setGridOptions({ maxHeight: tableHeight() }));
const canExport = computed(
  () => actions.value.includes('export') && Boolean(query.value.snapshot),
);

// 导出摘要只列姓名工号输入和筛选名称，不出现内部编号。
const conditions = computed(() => {
  const names = dailyFilters.map(
    (field) =>
      options.value[field]?.find(
        (item) => item.value === query.value.filters?.[field],
      )?.label,
  );
  return [query.value.search, ...names].filter(Boolean).join(' · ');
});

// 标题写当前分段有几个人，没读到时只写名称，不写 0 人。
const heading = computed(() =>
  query.value.snapshot
    ? `${t(tab.value)} ${$t('personnelRoster.people', { total: total.value })}`
    : t('title'),
);
// 说明里写清是哪一天的名单，用了哪些条件看下面的查询区。
const summary = computed(() => {
  const { day, snapshot } = query.value;
  return snapshot && day
    ? $t('osRoster.summary', { day })
    : $t('osRoster.unread');
});
const pages = computed(() => Math.ceil(total.value / turned.value.size)); // 手机翻页的总页数

// 已经停在清单页又查了别人，按新的文字从头查。改过条件后以页面上的为准。
onAsked(here, (name) => {
  form.value?.fill({ search: name }, true);
  search({ search: name }, 'ACTIVE');
});

// 表格最高占满一屏，少于几行时按内容高度。
function tableHeight() {
  return Math.max(height.value - 300, 400);
}

// 失权同步清空表格、弹层及查询内容。
function clear() {
  session.clear();
  expiry.stop();
  exporter.value?.clear();
  void latest(async () => ({ items: [], total: 0 }));
  selected.value = undefined;
  query.value = {};
  today.value = undefined;
  allowed.value = [];
  actions.value = [];
  options.value = {};
  filters.value = {};
  total.value = 0;
  rows.value = [];
  form.value?.fill({}, true);
  void grid.grid.reloadData?.([]);
  grid.setGridOptions({ columns: [] });
  failure.value = 'denied';
  loading.value = false;
}
onBeforeUnmount(() => {
  session.clear();
  expiry.stop();
});

// 每列最窄多宽，电脑上常用的列不用横着拖就能看全。
function width(field: string) {
  const widths: Record<string, number> = {
    actions: tab.value === 'ACTIVE' ? 72 : 135, // 在职只有一个动作，其余可能有两个
    company: 104,
    date: 108, // 日期要写全
    department: 76,
    exitReason: 108,
    lastDay: 108,
    name: 172, // 头像字和姓名，标记排在第二行
    payGroup: 100,
    position: 100,
    progress: 190, // 受阻的说法比较长
    store: 76,
  };
  return widths[field] ?? 88;
}

// 同一份列定义用于表头和自选列。
function columns(rows: DailyRow[]) {
  const fields = dailyColumns(tab.value, rows);
  if (rows.some((row) => visibleActions(row, tab.value).length))
    fields.push('actions');
  return fields.map((field) => ({
    field,
    title: t(field === 'date' && tab.value === 'PENDING' ? 'expected' : field),
    minWidth: width(field),
    slots: {
      default: ['actions', 'name', 'progress', 'status'].includes(field)
        ? field
        : 'text',
    },
  }));
}

// 首次查询和重新搜索均从空快照开始。
function search(values: DailyForm, active = tab.value) {
  filters.value = values;
  tab.value = active;
  query.value = {};
  failure.value = '';
  void grid.reload();
}

// 空结果的重置与查询区的重置相同。
function reset() {
  form.value?.fill({}, true);
  search({});
}

// 手机翻页改表格的页码再取数，查询依据和电脑上相同。
function turn(page: number) {
  const pager = grid.grid.getProxyInfo?.()?.pager;
  if (!pager) return;
  pager.currentPage = page;
  void grid.query();
}

// 取本次名单和菜单动作；跨页条件不读取正在填写的表单。
async function load({ paging }: PaginationQuery) {
  const current = session.start();
  const page = personnelPaging(paging, 'size');
  const snapshot =
    query.value.size === page.size ? query.value.snapshot : undefined;
  const values = snapshot
    ? { ...filters.value, day: query.value.day }
    : filters.value;
  const request = dailyRequest(values, tab.value, page, snapshot);
  loading.value = true;
  try {
    const [data, caps] = await Promise.all([
      roster.ListDaily(request),
      roster.PersonnelCapabilities({}),
    ]);
    if (current()) return accept(request, data, caps.items ?? []);
  } catch (error) {
    if (current()) rejectPage(error);
  }
  return { items: [], total: 0 };
}

// 更新名单、人数和快照时使用同一份返回值。
function accept(
  request: DailyQuery,
  data: DailyResult,
  caps: { action?: string; until?: string }[],
) {
  const result = dailyPage(data, request.snapshot);
  failure.value = '';
  loading.value = false;
  query.value = dayQuery(request, data);
  if (!request.day) today.value = data.day;
  allowed.value = data.exportFields ?? [];
  options.value = dailyOptions(data, $t('personnel.unset'));
  if (data.day && !request.day) form.value?.fill({ day: data.day });
  total.value = result.total;
  rows.value = result.items;
  turned.value = { page: request.page ?? 1, size: request.size ?? 20 };
  actions.value = caps.flatMap((item) => (item.action ? [item.action] : []));
  grid.setGridOptions({ columns: columns(result.items) });
  expiry.arm(caps);
  return result;
}

// 禁止继续使用冲突快照，重试明确从首页开始。
function rejectPage(error: unknown) {
  failure.value = personnelFailure(error) === 409 ? 'changed' : 'failed';
  loading.value = false;
  total.value = 0;
  rows.value = [];
  query.value = {};
  actions.value = [];
  grid.setGridOptions({ columns: [] });
}

// 保留不透明键和原查询，姓名不进入网址。
function open(row: DailyRow, action: string) {
  if (!visibleActions(row, tab.value).includes(action)) return;
  if (action === 'detail') selected.value = { ...query.value, key: row.key };
  else {
    // 再次入职沿用原工作查询，待入职查看仍按单据打开。
    if (action === 'rehire') rememberDaily(action, query.value, row.key);
    void router.push(entryTarget(row, action));
  }
}
</script>

<template>
  <OsPage :description="summary" :title="heading">
    <!-- 只能由后台动作打开办理入口。 -->
    <template #actions>
      <a-button
        v-if="actions.includes('enroll_submit')"
        @click="router.push(rosterTarget('enroll'))"
      >
        {{ t('enroll') }}
      </a-button>
      <a-button v-if="canExport" @click="exporter?.open()">
        {{ t('export') }}
      </a-button>
      <a-button
        v-if="actions.includes('entry')"
        type="primary"
        @click="router.push(rosterTarget('entry'))"
      >
        {{ t('entry') }}
      </a-button>
    </template>
    <RosterFilters
      ref="form"
      :initial="wanted"
      :options="options"
      @search="search($event)"
    />
    <section
      class="roster-card roster-look"
      :class="{ 'roster-unread': total === 0 }"
    >
      <OsSegment
        v-if="phone"
        :label="$t('osRoster.tabs')"
        :model-value="tab"
        :options="tabs"
        @update:model-value="search(filters, $event)"
      />
      <!-- 手机上表格只负责取数和页码，内容改成清单。 -->
      <Grid v-show="!phone" :table-title="t('title')">
        <template #table-title>
          <OsSegment
            v-if="!phone"
            :label="$t('osRoster.tabs')"
            :model-value="tab"
            :options="tabs"
            @update:model-value="search(filters, $event)"
          />
        </template>
        <template #text="{ row, column }">
          {{ screenValue(row, column.field, $t('personnel.unset')) }}
        </template>
        <template #name="{ row }">
          <RosterPerson :row="row" :tab="tab" @open="open(row, 'detail')" />
        </template>
        <!-- 办理进度和员工状态分别展示。 -->
        <template #status="{ row }">
          <RosterBadge
            :mark="statusMark(row.names?.status || row.fields?.status)"
          />
        </template>
        <template #progress="{ row }">
          <RosterBadge :mark="progressMark(row.progress)" />
        </template>
        <template #actions="{ row }">
          <a-button
            v-for="action in visibleActions(row, tab)"
            :key="action"
            class="px-1"
            type="link"
            @click="open(row, action)"
          >
            {{ t(action) }}
          </a-button>
        </template>
        <!-- 空白与错误有各自的恢复操作。 -->
        <template #empty>
          <RosterBlank
            v-if="!phone"
            :failure="failure"
            @reset="reset"
            @retry="search(filters)"
          />
        </template>
      </Grid>
      <template v-if="phone">
        <OsState v-if="loading" kind="loading" />
        <RosterList
          v-else-if="rows.length > 0"
          :page="turned.page"
          :pages="pages"
          :rows="rows"
          :tab="tab"
          @open="open"
          @turn="turn"
        />
        <RosterBlank
          v-else
          :failure="failure"
          @reset="reset"
          @retry="search(filters)"
        />
      </template>
    </section>
    <Opening
      v-if="
        route.name === 'PersonnelRoster' &&
        route.query.kind === 'enroll' &&
        actions.includes('enroll_submit')
      "
      @close="router.replace({ name: 'PersonnelRoster' })"
    />
    <DetailDrawer
      v-if="selected"
      :query="selected"
      :today="today"
      @close="selected = undefined"
      @refresh="search(filters)"
    />
    <ExportDrawer
      ref="exporter"
      :query="query"
      :total="total"
      :conditions="conditions"
      :allowed="allowed"
      :download="actions.includes('export_download')"
      @refresh="search(filters)"
    />
  </OsPage>
</template>

<style scoped>
/* 清单放在一块白底里，行与行之间只有一条细线。 */
.roster-card {
  min-width: 0;
  padding: var(--os-s2) 20px var(--os-s3);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s3) var(--os-s4);
  }
}

/* 没有人时不放翻页，还没读到也不写成共 0 条。 */
.roster-unread :deep(.vxe-pager) {
  display: none;
}

/* 表头用小一号的灰字，不铺底色，不画竖线。 */
.roster-card :deep(.vxe-grid) {
  --vxe-ui-font-color: var(--os-ink);
  --vxe-ui-table-header-background-color: var(--os-surface);
  --vxe-ui-table-header-font-color: var(--os-ink-2);
  --vxe-ui-table-row-hover-background-color: var(--os-sunken);
  --vxe-ui-table-border-color: var(--os-line);

  padding: 0;
}

/* 外框和竖线都去掉，列宽仍可以拖。 */
.roster-card :deep(.vxe-table--border-line) {
  display: none;
}

.roster-card :deep(.vxe-resizable::before) {
  opacity: 0;
}

.roster-card :deep(.vxe-header--column:hover .vxe-resizable::before) {
  opacity: 1;
}

/* 空白说明占满整行，文字靠左。 */
.roster-card :deep(.vxe-table--empty-content) {
  width: 100%;
  text-align: left;
}

.roster-card :deep(.vxe-header--column) {
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
}

.roster-card :deep(.vxe-body--column) {
  font-size: var(--os-t-md);
}
</style>
