<script setup lang="ts">
import type {
  DailyForm,
  DailyQuery,
  DailyResult,
  DailyRow,
} from './roster-daily';

// 新版花名册保留列表和滚动位置，办理、详情和导出独立打开。
import type { VbenFormSchema } from '#/adapter/form';
import type { PaginationQuery } from '#/api';

import { computed, onBeforeUnmount, ref, shallowRef } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { $t } from '@vben/locales';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { personnelFailure, personnelPaging, usePersonnel } from '#/api';

import DetailDrawer from './detail-drawer.vue';
import ExportDrawer from './export-drawer.vue';
import Opening from './opening/index.vue';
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
  progressKey,
  rosterExpiry,
  screenValue,
  visibleActions,
} from './roster-daily';
import { rosterTarget } from './roster-routes';
import {
  personnelGrid,
  PersonnelList,
  PersonnelQuery,
  PersonnelState,
  PersonnelTag,
} from './shared';

// 业务文案与字段值分开，技术枚举永不直接上屏。
const t = (key: string) => $t(`personnelRoster.${key}`);
const tab = ref('ACTIVE'); // 已选页签
const tabs = dailyTabs.map((key) => ({ key, label: t(key) })); // 页签名称
const filters = shallowRef<DailyForm>({}); // 上一次提交的查询条件
const query = shallowRef<DailyQuery>({}); // 同一笔查询的快照与页码
const today = ref<string>(); // 服务端未指定日期时的公司当天
const total = ref(0); // 后端按人去重的总数
const actions = ref<string[]>([]); // 服务端可办动作
const failure = ref(''); // 加载失败与名单变化分开
const selected = shallowRef<DailyQuery>(); // 当前详情
const exporter = ref<InstanceType<typeof ExportDrawer>>(); // 导出面板
const form = ref<InstanceType<typeof PersonnelQuery>>(); // 查询区
const route = useRoute(); // 在职录入在名册内办理
const router = useRouter();
const session = dailySession();
const expiry = rosterExpiry(clear); // 授权截止提醒
const { roster } = usePersonnel(clear);
const options = ref<Record<string, { label: string; value: string }[]>>({}); // 后端提供的获权筛选项
const allowed = ref<string[]>([]); // 本次允许导出的字段
// 旧分页请求不得覆盖最新名单。
const latest = latestList<{ items: DailyRow[]; total: number }>();
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: personnelGrid<DailyRow>([], (page) => latest(() => load(page))),
});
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

// 姓名与工号只使用一个完整匹配框，日期留空由公司日历处理。
const schema: VbenFormSchema[] = [
  {
    fieldName: 'search',
    label: t('search'),
    component: 'Input',
    componentProps: { allowClear: true, placeholder: t('keyword') },
  },
  ...dailyFilters.map((fieldName) => ({
    fieldName,
    label: t(fieldName),
    component: 'Select' as const,
    componentProps: () => ({
      allowClear: true,
      showSearch: true,
      optionFilterProp: 'label',
      options: options.value[fieldName] ?? [],
      placeholder: t(fieldName === 'status' ? 'ALL' : 'choose'),
    }),
  })),
  {
    fieldName: 'day',
    label: t('day'),
    component: 'DatePicker',
    componentProps: { valueFormat: 'YYYY-MM-DD', placeholder: t('today') },
  },
];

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
  void form.value?.api.resetForm();
  void grid.grid.reloadData?.([]);
  grid.setGridOptions({ columns: [] });
  failure.value = $t('personnel.denied');
}
onBeforeUnmount(() => {
  session.clear();
  expiry.stop();
});

// 取实际获准列，表格与列设置使用相同配置。
function width(field: string) {
  const widths: Record<string, number> = {
    name: 200,
    company: 160,
    actions: 135,
  };
  return widths[field] ?? 95;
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

// 空结果的重置与表单重置行为相同。
async function reset() {
  await form.value?.api.resetForm();
  search({});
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
  query.value = dayQuery(request, data);
  if (!request.day) today.value = data.day;
  allowed.value = data.exportFields ?? [];
  options.value = dailyOptions(data, $t('personnel.unset'));
  if (data.day && !request.day)
    void form.value?.api.setFieldValue('day', data.day);
  total.value = result.total;
  actions.value = caps.flatMap((item) => (item.action ? [item.action] : []));
  grid.setGridOptions({ columns: columns(result.items) });
  expiry.arm(caps);
  return result;
}

// 禁止继续使用冲突快照，重试明确从首页开始。
function rejectPage(error: unknown) {
  failure.value =
    personnelFailure(error) === 409
      ? t('changed')
      : `${t('failed')} ${t('failedHelp')}`;
  total.value = 0;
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
  <PersonnelList
    :active="tab"
    :tabs="tabs"
    @update:active="search(filters, $event)"
  >
    <template #query>
      <PersonnelQuery ref="form" :schema="schema" @search="search" />
    </template>
    <Grid :table-title="t('title')">
      <template #table-title>
        <div class="pl-1 text-base">
          {{ t('title') }}
          <span
            v-if="query.snapshot"
            class="text-muted-foreground ml-2 text-sm"
          >
            {{ t(tab) }} {{ $t('personnelRoster.people', { total }) }}
          </span>
        </div>
      </template>
      <!-- 只能由后台动作打开办理入口。 -->
      <template #toolbar-tools>
        <a-space class="mr-2">
          <a-button
            v-if="actions.includes('entry')"
            type="primary"
            @click="router.push(rosterTarget('entry'))"
          >
            {{ t('entry') }}
          </a-button>
          <a-button
            v-if="actions.includes('enroll_submit')"
            @click="router.push(rosterTarget('enroll'))"
          >
            {{ t('enroll') }}
          </a-button>
          <a-button v-if="canExport" @click="exporter?.open()">
            {{ t('export') }}
          </a-button>
        </a-space>
      </template>
      <template #text="{ row, column }">
        {{ screenValue(row, column.field, $t('personnel.unset')) }}
      </template>
      <template #name="{ row }">
        <a-button
          v-if="visibleActions(row, tab).includes('detail')"
          class="px-0"
          type="link"
          @click="open(row, 'detail')"
        >
          {{ row.fields?.name }}
        </a-button>
        <template v-else>{{ row.fields?.name }}</template>
        <a-tag v-for="(store, i) in row.supportNames" :key="i" color="purple">
          {{
            $t('personnelRoster.support', {
              store: store || $t('personnel.unset'),
            })
          }}
        </a-tag>
        <a-tag v-if="row.multiple" color="cyan">{{ t('multiple') }}</a-tag>
        <a-tag v-if="row.reentering" color="blue">{{ t('reentering') }}</a-tag>
      </template>
      <!-- 办理进度和员工状态分别展示。 -->
      <template #status="{ row }">
        <a-tag
          v-if="['LEAVING', '待离职'].includes(row.fields?.status)"
          color="red"
        >
          {{ $t('personnel.progress_LEAVING') }}
        </a-tag>
        <PersonnelTag
          v-else
          group="status"
          :value="row.names?.status || row.fields?.status"
        />
      </template>
      <template #progress="{ row }">
        <a-tag
          v-if="['STAFF_CHECK', 'RESCHEDULE_BLOCKED'].includes(row.progress)"
          color="red"
        >
          {{ t(progressKey(row.progress)) }}
        </a-tag>
        <PersonnelTag v-else :value="progressKey(row.progress)" />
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
        <PersonnelState
          :state="failure ? 'failed' : 'empty'"
          :message="failure"
          :empty-text="`${t('empty')} ${t('emptyHelp')}`"
          @retry="search(filters)"
        />
        <a-button v-if="!failure" @click="reset">
          {{ $t('personnel.reset') }}
        </a-button>
      </template>
    </Grid>
    <template #overlays>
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
    </template>
  </PersonnelList>
</template>
