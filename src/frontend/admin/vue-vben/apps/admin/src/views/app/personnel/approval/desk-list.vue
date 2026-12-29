<script setup lang="ts">
import type { DeskResponse, Tab, Ticket } from './desk';

import type { VbenFormSchema } from '#/adapter/form';
// 三个菜单共用查询和列表，原组织审批保留在原工作台。
import type { PaginationQuery } from '#/api';

import {
  computed,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  ref,
  shallowRef,
} from 'vue';
import { onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router';

import { $t } from '@vben/locales';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { personnelMessage, personnelPaging, usePersonnel } from '#/api';

import { blockedText } from '../../workbench/pending/blocked/labels';
import {
  duration,
  linkedDesk,
  tabsFor,
} from '../../workbench/pending/blocked/list';
import {
  personnelGrid,
  PersonnelList,
  PersonnelQuery,
  PersonnelState,
  PersonnelTag,
} from '../shared';
import { deskPage, deskQuery, deskTime, readDesk, storeChoices } from './desk';
import DeskDrawer from './desk-drawer.vue';
import { t } from './labels';
import { columnsFor, panels, registration, specificMatter } from './registry';

const props = defineProps<{ tab: Tab }>();
const active = ref<Tab>(props.tab); // 当前菜单内的页签
const tabs = ref<{ key: string; label: string }[]>([]); // 待办获权统计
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

const page = deskPage(); // 当前查询
const opening = shallowRef<Ticket>(); // 本次工作台告知的名单核对范围
const total = ref(0); // 授权总数
const zone = ref(''); // 账套时区
const error = ref(''); // 加载失败
const filters = shallowRef<Record<string, unknown>>({});
const stores = ref<{ label: string; value: string }[]>([]); // 门店选项
const form = ref<InstanceType<typeof PersonnelQuery>>();
const drawer = ref<InstanceType<typeof DeskDrawer>>();
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: personnelGrid<Ticket>([], load),
});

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
  const minWidth = sizes[field] ?? 100;
  return {
    field,
    title:
      active.value === 'blocked' &&
      (field.startsWith('blocked') || field === 'submitter')
        ? blockedText(field)
        : t(title),
    minWidth,
    showOverflow: true,
    fixed: field === 'actions' ? ('right' as const) : undefined,
    slots: { default: field },
  };
}

// 只消费当前查询接受的结果，不接受切换前迟到的旧链接。
function updateTabs(data: DeskResponse) {
  if (data.tab) active.value = data.tab;
  const choices = tabsFor(props.tab, data);
  tabs.value = choices.map(({ key, count }) => ({
    key,
    label: `${blockedText(key)} ${count}`,
  }));
  if (data.selected && active.value === 'blocked')
    drawer.value?.open(data.selected);
  link = {};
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
  grid.setGridOptions({
    columns: columnsFor(active.value, data.items ?? []).map((field) =>
      column(field),
    ),
  });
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
  try {
    return await page.read(() => linkedDesk(requested, link, read), accept);
  } catch (error_) {
    error.value = personnelMessage(error_);
    total.value = 0;
    opening.value = undefined;
    return { items: [], total: 0 };
  }
}

// 撤权立即清空原有选择、资料和列。
function clear() {
  page.clear();
  drawer.value?.close();
  link = {};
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
    drawer.value?.close();
    page.clear();
  }
  void grid.reload();
}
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
</script>

<template>
  <PersonnelList :tabs="tabs" :active="active" @update:active="switchTab">
    <template #query>
      <PersonnelQuery ref="form" :schema="schema" @search="search" />
    </template>
    <Grid :table-title="titleText">
      <template #table-title>
        <span class="text-base">{{ titleText }}</span>
        <span v-if="!error" class="text-muted-foreground ml-3 text-sm">{{
          $t('personnelDesk.total', { count: total })
        }}</span>
      </template>
      <!-- 独立名单按批次分页，不能与审批行的总数相加。 -->
      <template #toolbar-tools>
        <a-button v-if="opening" type="link" @click="drawer?.open(opening)">
          {{ t('OPENING') }}
        </a-button>
      </template>
      <!-- 事项、审批进度和处理意见按菜单分列。 -->
      <template #title="{ row }">
        <a-tag v-if="specificMatter(row)" color="blue">
          {{ t(specificMatter(row) ?? '') }}
        </a-tag>
        <PersonnelTag
          v-else-if="registration(row)"
          group="matter"
          :value="registration(row)?.key"
        />
        <span v-else>{{ row.title }}</span>
      </template>
      <template #blockedSince="{ row }">
        {{ elapsed(row.blockedSince) }}
      </template>
      <template #blockedReason="{ row }">
        <span class="text-destructive">{{ row.blockedReason }}</span>
      </template>
      <template #progress="{ row }">
        <PersonnelTag
          :value="
            registration(row)?.route === 'PersonnelMove' &&
            row.state === 'RETURNED'
              ? 'SUBMIT'
              : row.progress
          "
        />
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
          'employeeName',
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
        <a-button type="link" size="small" @click="drawer?.open(row)">
          {{ t(tab === 'pending' ? 'process' : 'view') }}
        </a-button>
        <a-button
          v-if="tab === 'mine' && row.actions?.includes('WITHDRAW')"
          type="link"
          size="small"
          @click="drawer?.open(row)"
        >
          {{ t('WITHDRAW') }}
        </a-button>
        <a-button
          v-for="action in shortcuts(row)"
          :key="action"
          type="link"
          size="small"
          @click="resume(row, action)"
        >
          {{ t(action) }}
        </a-button>
      </template>
      <!-- 失败重查首页，不重用冲突的快照。 -->
      <template #empty>
        <PersonnelState
          :state="error ? 'failed' : 'empty'"
          :message="error"
          :empty-text="emptyText"
          @retry="grid.reload()"
        />
      </template>
    </Grid>
    <template #overlays>
      <DeskDrawer
        ref="drawer"
        :tab="active"
        :zone="zone"
        @refresh="grid.reload()"
      />
    </template>
  </PersonnelList>
</template>
