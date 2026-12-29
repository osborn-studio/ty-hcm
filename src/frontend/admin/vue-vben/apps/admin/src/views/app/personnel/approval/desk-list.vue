<script setup lang="ts">
import type { Tab, Ticket } from './desk';

import type { VbenFormSchema } from '#/adapter/form';
// 三个菜单共用查询和列表，原组织审批保留在原工作台。
import type { PaginationQuery } from '#/api';

import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  ref,
  shallowRef,
} from 'vue';
import { useRouter } from 'vue-router';

import { $t } from '@vben/locales';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { personnelMessage, personnelPaging, usePersonnel } from '#/api';

import {
  personnelGrid,
  PersonnelList,
  PersonnelQuery,
  PersonnelState,
  PersonnelTag,
} from '../shared';
import { deskPage, deskQuery, deskTime, storeChoices } from './desk';
import DeskDrawer from './desk-drawer.vue';
import { t } from './labels';
import { columnsFor, panels, registration } from './registry';

const props = defineProps<{ tab: Tab }>();
const { approval } = usePersonnel(clear);
const router = useRouter();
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
    label: t(props.tab === 'handled' ? 'handledDate' : 'submittedDate'),
    component: 'RangePicker',
    componentProps: { valueFormat: 'YYYY-MM-DD' },
  },
];

// 文字列允许展开，较窄窗口保留操作列。
function column(field: string) {
  const title =
    props.tab === 'mine' && field === 'submittedAt' ? 'createdAt' : field;
  const minWidth =
    (
      {
        content: 185,
        submittedAt: 154,
        handledAt: 154,
        opinion: 175,
        waiting: 180,
        requiredAction: 140,
        actions: 110,
      } as Record<string, number>
    )[field] ?? 100;
  return {
    field,
    title: t(title),
    minWidth,
    showOverflow: true,
    fixed: field === 'actions' ? ('right' as const) : undefined,
    slots: { default: field },
  };
}

// 任何时候重新打开菜单均由当前账号读取。
async function load({ paging }: PaginationQuery) {
  const { page: current, pageSize } = personnelPaging(paging);
  const query = deskQuery(
    props.tab,
    filters.value,
    { page: current, pageSize: pageSize ?? 20 },
    page.snapshot,
  );
  try {
    return await page.read(
      () => approval.PersonnelApprovalDesk(query),
      (data) => {
        error.value = '';
        zone.value = data.zone ?? '';
        total.value = Number(data.total ?? 0);
        stores.value = storeChoices(data.stores);
        const objectId = data.openingObjects?.[0];
        opening.value =
          objectId && props.tab === 'pending'
            ? { objectId, kind: 'OPENING', title: t('OPENING') }
            : undefined;
        grid.setGridOptions({
          columns: columnsFor(props.tab, data.items ?? []).map((field) =>
            column(field),
          ),
        });
      },
    );
  } catch (error_) {
    error.value = personnelMessage(error_);
    total.value = 0;
    return { items: [], total: 0 };
  }
}

// 撤权立即清空原有选择、资料和列。
function clear() {
  page.clear();
  drawer.value?.close();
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
onActivated(() => {
  if (inactive) void grid.reload();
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
  if (props.tab !== 'mine' || !registration(row)?.route) return [];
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
  <PersonnelList>
    <template #query>
      <PersonnelQuery ref="form" :schema="schema" @search="search" />
    </template>
    <Grid :table-title="t(tab)">
      <template #table-title>
        <span class="text-base">{{ t(tab) }}</span>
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
        <PersonnelTag
          v-if="registration(row)"
          group="matter"
          :value="registration(row)?.key"
        />
        <span v-else>{{ row.title }}</span>
      </template>
      <template #progress="{ row }">
        <PersonnelTag
          :value="
            registration(row)?.key === 'MOVE' && row.state === 'RETURNED'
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
        <span v-if="key === 'waiting' && row.situation">{{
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
          :empty-text="tab === 'pending' ? t('empty') : undefined"
          @retry="grid.reload()"
        />
      </template>
    </Grid>
    <template #overlays>
      <DeskDrawer
        ref="drawer"
        :tab="tab"
        :zone="zone"
        @refresh="grid.reload()"
      />
    </template>
  </PersonnelList>
</template>
