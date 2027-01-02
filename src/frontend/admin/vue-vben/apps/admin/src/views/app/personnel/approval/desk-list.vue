<script setup lang="ts">
import type { DeskResponse, Tab, Ticket } from './desk';

import type { VbenFormSchema } from '#/adapter/form';
// 三个菜单共用查询和列表，原组织审批保留在原工作台。
import type { PaginationQuery } from '#/api';
import type { RowAction } from '#/views/app/workflow/tickets';

import {
  computed,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  shallowRef,
} from 'vue';
import { onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router';

import { $t } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  personnelLabel,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { OsNotice, OsRow, OsState, OsStatus } from '#/components/os';
import { onAsked, takeAsked } from '#/layouts/shell/asked';
import { takeCase } from '#/stores/linked-case';
import {
  RowActions,
  say,
  TicketFrame,
  TicketQuery,
  ticketRows,
  TicketState,
} from '#/views/app/workflow/tickets';

import { blockedText } from '../../workbench/pending/blocked/labels';
import {
  duration,
  linkedCase,
  linkedDesk,
  tabsFor,
} from '../../workbench/pending/blocked/list';
import { personnelGrid, PersonnelTag } from '../shared';
import { columnWidth } from '../shared/personnel-grid';
import { deskPage, deskQuery, deskTime, readDesk, storeChoices } from './desk';
import DeskDrawer from './desk-drawer.vue';
import { t } from './labels';
import { columnsFor, panels, registration, specificMatter } from './registry';

const props = defineProps<{ tab: Tab }>();
const active = ref<Tab>(props.tab); // 当前菜单内的页签
const tabs = ref<{ count: string; key: string; label: string }[]>([]); // 待办获权统计
const titleText = computed(() =>
  active.value === 'blocked' ? blockedText('blocked') : t(props.tab),
);
// 加载失败和空列表分开显示。
const emptyText = computed(() => {
  if (active.value === 'blocked') return blockedText('empty');
  if (props.tab === 'mine') return t('emptyMine');
  return props.tab === 'pending' ? t('empty') : t('emptyHandled');
});
const { approval } = usePersonnel(clear);
const router = useRouter();
const route = useRoute(); // 跳转时仅取页签和原单定位
let link = route.query; // 只消费一次，避免刷新重复打开
// 待办网址带的单据，只有我的待办才取，同样只用一次。
let carried = props.tab === 'pending' ? takeCase() : undefined;
const missing = ref(false); // 带的单据不在本人的待办里
const here = '/app/workbench/pending'; // 顶栏查找按这个地址把文字交过来
const named = props.tab === 'pending' ? takeAsked(here) : ''; // 第一次打开时要找的姓名

const page = deskPage(); // 当前查询
const opening = shallowRef<Ticket>(); // 本次工作台告知的名单核对范围
const total = ref(0); // 授权总数
const zone = ref(''); // 账套时区
const error = ref(''); // 加载失败
const filters = shallowRef<Record<string, unknown>>(
  named ? { keyword: named } : {},
);
const stores = ref<{ label: string; value: string }[]>([]); // 门店选项
const form = ref<InstanceType<typeof TicketQuery>>();
const drawer = ref<InstanceType<typeof DeskDrawer>>();
const list = ticketRows<Ticket>(); // 手机清单与表格同一批行
const { busy, pages, rows } = list;
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    ...personnelGrid<Ticket>([], (query) =>
      list.read(personnelPaging(query.paging), () => load(query)),
    ),
    // 整页一起滚动，表格按行数撑高。内容长时换行，不截断。
    align: 'left',
    height: undefined,
    showOverflow: false,
  },
});

// 页头写现在的情况。没读到时只写页面名字，不写成 0 件。
const heading = computed(() => {
  if (busy.value || error.value) return titleText.value;
  const count = total.value;
  if (Object.values(filters.value).some(Boolean))
    return say('desk.found', { count });
  const key = `desk.${active.value}`;
  return count ? say(key, { count }) : say(`${key}None`);
});
// 已办理常按日期找，待办和发起的先按姓名和事项找。
const common =
  props.tab === 'handled'
    ? ['keyword', 'matter', 'dates']
    : ['keyword', 'matter'];

// 事项按后端名称筛选，门店按服务端提供的标识查询。
const schema: VbenFormSchema[] = [
  {
    fieldName: 'keyword',
    label: t('keyword'),
    component: 'Input',
    componentProps: { allowClear: true, placeholder: t('searchHint') },
  },
  {
    fieldName: 'matter',
    label: t('title'),
    component: 'Select',
    componentProps: {
      allowClear: true,
      placeholder: t('choose'),
      options: panels
        .filter((p) => p.key !== 'OPENING')
        .map((p) => ({ value: p.title, label: t(p.key) })),
    },
  },
  {
    fieldName: 'storeId',
    label: t('storeName'),
    component: 'Select',
    componentProps: () => ({
      allowClear: true,
      placeholder: t('choose'),
      showSearch: true,
      optionFilterProp: 'label',
      options: stores.value,
    }),
  },
  // 公司日期按日历字符串提交。
  {
    fieldName: 'dates',
    label: t(active.value === 'handled' ? 'handledDate' : 'submittedDate'),
    component: 'RangePicker',
    componentProps: { valueFormat: 'YYYY-MM-DD' },
  },
];

// 线稿列宽。
const widths: Record<string, number> = {
  content: 185,
  submittedAt: 154,
  handledAt: 154,
  opinion: 175,
  waiting: 180,
  requiredAction: 140,
  actions: 110,
};

// 图29在标准桌面同屏核实原因、时长和经办人，操作列只需容纳一个按钮。
const blockedWidths: Record<string, number> = {
  title: 84, // 事项
  employeeName: 90, // 员工
  staffNo: 78, // 工号
  storeName: 72, // 门店
  positionName: 80, // 岗位
  content: 142, // 内容
  effectiveOn: 106, // 生效日期
  blockedStep: 100, // 卡在哪一步
  blockedReason: 178, // 为什么卡住
  blockedSince: 86, // 卡了多久
  submitter: 90, // 经办人
  actions: 64, // 处理
};

// 文字列允许展开，较窄窗口保留操作列。
function column(field: string) {
  const title =
    active.value === 'mine' && field === 'submittedAt' ? 'createdAt' : field;
  const sizes = active.value === 'blocked' ? blockedWidths : widths;
  const minWidth = columnWidth(sizes[field] ?? 100);
  return {
    field,
    title:
      active.value === 'blocked' &&
      (field.startsWith('blocked') || field === 'submitter')
        ? blockedText(field)
        : t(title),
    minWidth,
    showOverflow: false,
    fixed: field === 'actions' ? ('right' as const) : undefined,
    slots: { default: field },
  };
}

// 只消费当前查询接受的结果，不接受切换前迟到的旧链接。
function updateTabs(data: DeskResponse) {
  if (data.tab) active.value = data.tab;
  const choices = tabsFor(props.tab, data);
  tabs.value = choices.map(({ key, count }) => ({
    count,
    key,
    label: blockedText(key),
  }));
  // 只打开单据，办不办由本人决定。
  if (data.selected) drawer.value?.open(data.selected);
  missing.value = Boolean(data.missing);
  link = {};
  carried = undefined;
}

// 换页签沿用查询条件，快照和列重新取。
function switchTab(key: string) {
  if (key === active.value || (key !== 'pending' && key !== 'blocked')) return;
  page.clear();
  active.value = key;
  opening.value = undefined;
  void grid.grid.reloadData?.([]);
  void grid.reload();
}

// 时长缺失不展示猜测值。
function elapsed(since?: string) {
  const value = duration(since);
  return value ? blockedText(value[0], { count: value[1] }) : '';
}

// 筛选选项、表格和总数均取同一页。
function accept(data: DeskResponse) {
  updateTabs(data);
  error.value = '';
  zone.value = data.zone ?? '';
  total.value = Number(data.total ?? 0);
  stores.value = storeChoices(data.stores);
  const { openingObjects } = data;
  opening.value =
    openingObjects?.length && active.value === 'pending'
      ? { openingObjects, kind: 'OPENING', title: t('OPENING') }
      : undefined;
  grid.setGridOptions({ columns: columnsOf(data.items) });
}

// 没有行时不画只剩「操作」的表头。
function columnsOf(items: Ticket[] = []) {
  if (items.length === 0) return [];
  return columnsFor(active.value, items).map((field) => column(field));
}

// 每次打开菜单以当前人事权限读取。
async function load({ paging }: PaginationQuery) {
  const { page: current, pageSize = 20 } = personnelPaging(paging);
  const size = { page: current, pageSize };
  const requested = active.value;
  const read = (tab: Tab) => {
    const paging = tab === requested ? size : { ...size, page: 1 };
    return readDesk(
      approval,
      deskQuery(tab, filters.value, paging, page.snapshot),
    );
  };
  // 找带编号的单据时不受页面筛选影响，仍然只查我的待办。
  const seek: Parameters<typeof linkedCase>[2] = (paging, snapshot) =>
    readDesk(approval, deskQuery('pending', {}, paging, snapshot));
  const open = async () =>
    linkedCase(await linkedDesk(requested, link, read), carried, seek);
  try {
    return await page.read(open, accept);
  } catch (error_) {
    error.value = personnelMessage(error_, 'failed');
    total.value = 0;
    opening.value = undefined;
    return { items: [], total: 0 };
  }
}

// 撤权立即清空原有选择、资料和列。
function clear() {
  page.clear();
  list.clear();
  drawer.value?.close();
  link = {};
  carried = undefined;
  missing.value = false;
  tabs.value = [];
  active.value = props.tab;
  filters.value = {};
  stores.value = [];
  opening.value = undefined;
  total.value = 0;
  error.value = $t('personnel.denied');
  void form.value?.api.resetForm();
  void grid.grid.reloadData?.([]);
  grid.setGridOptions({ columns: [] });
}

// 换页签清空内容，回来沿用查询。
let inactive = false;
onDeactivated(() => {
  inactive = true;
  page.clear();
  drawer.value?.close();
  void grid.grid.reloadData?.([]);
});
// 重入工作台时重新核验链接，不在已办理或我发起的菜单切换。
function follow(query: typeof route.query) {
  if (props.tab === 'pending') {
    active.value = props.tab;
    link = query;
    carried = takeCase();
    drawer.value?.close();
    page.clear();
  }
  void grid.reload();
}

// 已经停在待办清单又查了别人，按新的姓名从头查。之后以页面上填的为准。
if (props.tab === 'pending')
  onAsked(here, (name) => {
    active.value = props.tab;
    drawer.value?.close();
    page.clear();
    filters.value = { keyword: name };
    void fillName(name);
    void grid.reload();
  });

// 查询区与实际条件保持一致，别的条件同时清掉。
async function fillName(name: string) {
  await form.value?.api.resetForm();
  await form.value?.api.setValues({ keyword: name });
}
onMounted(() => named && void fillName(named));
onBeforeRouteUpdate((to) => {
  if (props.tab === 'pending' && to.name === route.name) follow(to.query);
});
onActivated(() => {
  if (inactive) follow(route.query);
  inactive = false;
});
onBeforeUnmount(() => page.clear());

// 搜索从首页重新开始。
function search(values: Record<string, unknown>) {
  filters.value = values;
  void grid.reload();
}

// 仅展示获准的经办快捷动作。
function shortcuts(row: Ticket) {
  if (active.value !== 'mine' || !registration(row)?.route) return [];
  return (
    row.actions?.filter((a) => ['PROXY', 'REVISE', 'VERIFY'].includes(a)) ?? []
  );
}

// 跳转只带定位和业务动作，资料由经办页重读。
function resume(row: Ticket, action: string) {
  const name = registration(row)?.route;
  if (name) void router.push({ name, query: { caseId: row.caseId, action } });
}

// 每行只露一个动作：能办的事优先，没有就看详情。详情从姓名进入。
function rowActions(row: Ticket): RowAction[] {
  if (props.tab === 'pending') return [{ key: 'open', label: t('process') }];
  const jumps = shortcuts(row).map((key) => ({ key, label: t(key) }));
  if (jumps.length > 0) return jumps;
  const undo = props.tab === 'mine' && row.actions?.includes('WITHDRAW');
  return [{ key: 'open', label: t(undo ? 'WITHDRAW' : 'view') }];
}

// 撤回仍在详情里核对后再确认，不在清单上直接办。
function choose(row: Ticket, key: string) {
  if (key === 'open') drawer.value?.open(row);
  else resume(row, key);
}

// 异动退回后回到待提交，其余按服务端进度显示。
function progressOf(row: Ticket) {
  return registration(row)?.route === 'PersonnelMove' &&
    row.state === 'RETURNED'
    ? 'SUBMIT'
    : row.progress;
}

// 事项名称和筛选项同一个叫法，未登记的事项沿用服务端文字。
function matterOf(row: Ticket) {
  const known = specificMatter(row);
  if (known) return t(known);
  const kind = registration(row)?.key;
  return kind ? personnelLabel('matter', kind) : row.title;
}

// 我发起的可以点姓名看详情。没有姓名权限时改点事项。
function linked(row: Ticket, field: string) {
  if (props.tab !== 'mine') return false;
  return field === (row.employeeName ? 'employeeName' : 'title');
}
</script>

<template>
  <TicketFrame
    :active="active"
    :busy="busy"
    :description="error ? undefined : say(`desk.${active}Hint`)"
    :empty="emptyText"
    :label="say('desk.label')"
    :message="error"
    :pages="pages"
    :rows="rows"
    :tabs="tabs"
    :title="heading"
    @retry="grid.reload()"
    @turn="list.turn(grid, $event)"
    @update:active="switchTab"
  >
    <!-- 独立名单按批次分页，不能与审批行的总数相加。 -->
    <template v-if="opening" #actions>
      <Button @click="drawer?.open(opening)">{{ t('OPENING') }}</Button>
    </template>
    <template #query>
      <!-- 不说是哪种原因，都只打开列表。 -->
      <OsNotice v-if="missing">{{ t('notPending') }}</OsNotice>
      <TicketQuery
        ref="form"
        :common="common"
        :schema="schema"
        :used="filters"
        @search="search"
      />
    </template>
    <Grid>
      <!-- 事项、审批进度和处理意见按菜单分列。 -->
      <template #title="{ row }">
        <button
          v-if="linked(row, 'title')"
          class="ticket-open"
          type="button"
          @click="drawer?.open(row)"
        >
          {{ matterOf(row) }}
        </button>
        <span v-else>{{ matterOf(row) }}</span>
      </template>
      <template #employeeName="{ row }">
        <button
          v-if="linked(row, 'employeeName')"
          :aria-label="say('desk.open', { name: row.employeeName })"
          class="ticket-open"
          type="button"
          @click="drawer?.open(row)"
        >
          {{ row.employeeName }}
        </button>
        <span v-else>{{ row.employeeName }}</span>
      </template>
      <template #blockedSince="{ row }">
        {{ elapsed(row.blockedSince) }}
      </template>
      <template #blockedReason="{ row }">
        <OsStatus v-if="row.blockedReason" kind="bad">
          {{ row.blockedReason }}
        </OsStatus>
      </template>
      <template #progress="{ row }">
        <PersonnelTag :value="progressOf(row)" />
      </template>
      <template #decision="{ row }">
        <PersonnelTag group="action" :value="row.decision" />
      </template>
      <template
        v-for="key in ['submittedAt', 'handledAt']"
        :key="key"
        #[key]="{ row }"
      >
        {{ deskTime(row[key], zone) }}
      </template>
      <!-- 接收步骤不额外拼接员工信息。 -->
      <template
        v-for="key in [
          'blockedStep',
          'staffNo',
          'content',
          'storeName',
          'positionName',
          'effectiveOn',
          'submitter',
          'requiredAction',
          'waiting',
          'opinion',
        ]"
        :key="key"
        #[key]="{ row }"
      >
        {{ row[key] }}
        <span v-if="key === 'waiting' && row.situation" class="ml-1">{{
          row.situation
        }}</span>
      </template>
      <template #actions="{ row }">
        <RowActions
          :actions="rowActions(row)"
          :name="row.employeeName"
          @choose="choose(row, $event)"
        />
      </template>
      <template #loading><OsState kind="loading" /></template>
      <!-- 失败重查首页，不重用冲突的快照。 -->
      <template #empty>
        <TicketState
          v-if="!busy"
          :empty="emptyText"
          :message="error"
          @retry="grid.reload()"
        />
      </template>
    </Grid>
    <!-- 手机上第一行写谁的什么事，第二行写内容，第三行写轮到谁。 -->
    <template #row="{ row }">
      <OsRow>
        <button
          v-if="tab === 'mine'"
          class="ticket-open"
          type="button"
          @click="drawer?.open(row)"
        >
          {{ row.employeeName || matterOf(row) }}
        </button>
        <template v-else>{{ row.employeeName || matterOf(row) }}</template>
        <span v-if="row.employeeName" class="ticket-kind">
          {{ matterOf(row) }}
        </span>
        <template #meta>
          <span v-if="row.content" class="ticket-wide">{{ row.content }}</span>
          <OsStatus v-if="row.blockedReason && active === 'blocked'" kind="bad">
            {{ row.blockedReason }} {{ elapsed(row.blockedSince) }}
          </OsStatus>
          <PersonnelTag
            v-if="active === 'mine' && row.progress"
            :value="progressOf(row)"
          />
          <PersonnelTag
            v-if="active === 'handled' && row.decision"
            group="action"
            :value="row.decision"
          />
          <span v-if="row.requiredAction">{{ row.requiredAction }}</span>
          <span v-if="active === 'mine' && row.waiting">
            {{ row.waiting }} {{ row.situation }}
          </span>
          <span v-if="row.handledAt && active === 'handled'">
            {{ deskTime(row.handledAt, zone) }}
          </span>
        </template>
        <template #action>
          <RowActions
            :actions="rowActions(row)"
            :name="row.employeeName"
            @choose="choose(row, $event)"
          />
        </template>
      </OsRow>
    </template>
    <template #overlays>
      <DeskDrawer
        ref="drawer"
        :tab="active"
        :zone="zone"
        @refresh="grid.reload()"
      />
    </template>
  </TicketFrame>
</template>
<style scoped>
/* 姓名可以点开详情，加粗黑字，移上去出下划线，和花名册一样。 */
.ticket-open {
  min-height: 28px;
  font-weight: var(--os-w-medium);
  color: var(--os-ink);
  text-align: left;
  overflow-wrap: anywhere;

  @media (width <= 760px) {
    min-width: 44px;
    min-height: 44px;
  }

  &:hover {
    text-decoration: underline;
  }
}

/* 事项跟在姓名后面，内容单独占一行。 */
.ticket-kind {
  margin-left: var(--os-s2);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
}

.ticket-wide {
  flex-basis: 100%;
}
</style>
