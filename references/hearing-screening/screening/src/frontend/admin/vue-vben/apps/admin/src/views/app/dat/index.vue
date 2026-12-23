<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { DatRow } from './data';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type {
  screeningservicev1_SessionComboBinding as Binding,
  screeningservicev1_SessionInfo as SessionInfo,
} from '#/api';

import { computed, h, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Page, useVbenDrawer } from '@vben/common-ui';
import {
  LucideFilePenLine,
  LucideFileText,
  LucideHardDrive,
  LucideNotebookPen,
} from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  datJourneyStatusList,
  datJourneyStatusToColor,
  datJourneyStatusToName,
  fetchDatRowData,
  fetchDatSessionBinding,
  fetchListDatSessions,
  fetchListDatSubjects,
  PaginationQuery,
  useCreateDatExport,
} from '#/api';
import { bizErrMsg } from '#/utils/biz-error';

import AnswerDetailDrawer from './answer-detail-drawer.vue';
import BindingDrawer from './binding-drawer.vue';
import { buildDatColumns, flattenRowData } from './data';
import ExportRecordDrawer from './export-drawer.vue';
import SessionBar from './session-bar.vue';
import SubjectEditDrawer from './subject-edit-drawer.vue';

// 受试记录工作台（DAT-01/02/05）：场次选择 + 绑定管理 + 三列精简列表（PRD v1.4 §5.5）
const route = useRoute();
const router = useRouter();

const sessions = ref<SessionInfo[]>([]);
const activityCode = ref('');
const binding = ref<Binding | undefined>();
const loaded = ref(false);

// 排序展示态（签到/筛查时间倒序切换）
const sortBy = ref<'created' | 'screened'>('created');
// 最近一次列表 query DSL 快照（导出 filterJson 同源）
const lastQueryJson = ref('{}');

// 工作台可见性（加载中或存在场次时显示，否则空态；场次头部行与网格共用）
const showWorkbench = computed(
  () => !loaded.value || sessions.value.length > 0,
);

// ============ 列表（静态三列 + 操作列） ============

const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      componentProps: {
        allowClear: true,
        placeholder: $t('page.dat.filter.subjectNoPlaceholder'),
      },
      fieldName: 'keyword',
      label: $t('page.dat.filter.subjectNo'),
    },
    {
      component: 'Select',
      componentProps: {
        allowClear: true,
        options: datJourneyStatusList,
        placeholder: $t('ui.placeholder.select'),
      },
      fieldName: 'journey_status',
      label: $t('page.dat.journeyStatus'),
    },
    {
      component: 'Select',
      componentProps: {
        allowClear: true,
        options: [
          { label: $t('enum.dat.acceptFollowUp.YES'), value: 'true' },
          { label: $t('enum.dat.acceptFollowUp.NO'), value: 'false' },
        ],
        placeholder: $t('ui.placeholder.select'),
      },
      fieldName: 'accept_follow_up',
      label: $t('page.dat.acceptFollowUp'),
    },
    {
      component: 'Select',
      componentProps: {
        allowClear: true,
        options: [
          { label: $t('page.dat.filter.hasFile'), value: 'true' },
          { label: $t('page.dat.filter.noFile'), value: 'false' },
        ],
        placeholder: $t('ui.placeholder.select'),
      },
      fieldName: 'has_device_file',
      label: $t('page.dat.filter.hasDeviceFile'),
    },
  ],
};

const gridOptions: VxeGridProps<DatRow> = {
  columns: buildDatColumns(),
  height: 'auto',
  pagerConfig: { pageSizes: [20, 50, 100] },
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        // 场次未就绪时空列表（初始挂载早于场次加载）
        if (!activityCode.value) return { items: [], total: 0 };
        const params = new PaginationQuery({
          formValues: { ...formValues, activity_code: activityCode.value },
          orderBy: [
            sortBy.value === 'screened' ? '-screened_at' : '-created_at',
          ],
          paging: { page: page.currentPage, pageSize: page.pageSize },
        });
        // 当前筛选快照（导出 filterJson 与列表 query 同源，契约 §3.4）
        lastQueryJson.value = params.toRawParams().query ?? '{}';
        // 列表固定走脱敏路由（三列均非敏感字段，明文路由随明文切换下线，PRD v1.4 §5.5 规则 5）
        const list = await fetchListDatSubjects(params);
        const items = (list.items ?? []) as DatRow[];
        await hydrateRows(items);
        return { items, total: Number(list.total ?? 0) };
      },
    },
  },
  rowConfig: { isHover: true },
  stripe: true,
  toolbarConfig: { custom: false, refresh: true, zoom: true },
};

// 批量行数据装配（本页 ids 一次批量，禁逐行 N+1；供操作列答卷抽屉与设备文件计数）
async function hydrateRows(items: DatRow[]) {
  const ids = items.map((it) => it.id ?? 0).filter(Boolean);
  // 无有效 ID（空页）时跳过批量读
  if (ids.length === 0) return;
  const rowData = await fetchDatRowData(ids);
  const flat = flattenRowData(rowData.items ?? []);
  // 行内附加数据回填（_answers/_deviceFileCount）
  for (const it of items) {
    Object.assign(it, flat.get(it.id ?? 0) ?? {});
  }
}

const [Grid, gridApi] = useVbenVxeGrid({ formOptions, gridOptions });

// ============ 场次与绑定 ============

// 场次清单加载（服务端已按 6 个月窗过滤、开始日期倒序；默认选中最近开始场次）
async function loadSessions() {
  const resp = await fetchListDatSessions();
  sessions.value = resp.items ?? [];
  const codes = new Set(sessions.value.map((s) => s.activityCode));
  // 当前选中不存在（首进/场次过期消失）时优先回放路由带回的场次（如检测录入返回），再回落到第一项
  if (!activityCode.value || !codes.has(activityCode.value)) {
    const queryCode = String(route.query.activityCode ?? '');
    activityCode.value =
      queryCode && codes.has(queryCode)
        ? queryCode
        : (sessions.value[0]?.activityCode ?? '');
  }
}

// 绑定信息加载（未绑定返回空 binding，非 404）
async function loadBinding() {
  if (!activityCode.value) {
    binding.value = undefined;
    return;
  }
  const resp = await fetchDatSessionBinding(activityCode.value);
  binding.value = resp.binding;
}

// 切换场次：绑定条/列表联动（列为静态三列，无需随场次重建）
async function handleSessionChange(code: string) {
  activityCode.value = code;
  await loadBinding();
  await gridApi.reload();
}

// 绑定/换绑抽屉（关闭后刷新绑定条与场次清单；列表列静态，无需重建）
const [BindDrawer, bindDrawerApi] = useVbenDrawer({
  connectedComponent: BindingDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      loadBinding();
      loadSessions();
    }
  },
});

function handleBind() {
  bindDrawerApi.setData({
    activityCode: activityCode.value,
    currentComboId: binding.value?.comboId,
  });
  bindDrawerApi.open();
}

// ============ 导出（DAT-04） ============

const { mutateAsync: createExport } = useCreateDatExport();

// 导出记录抽屉
const [ExportDrawer, exportDrawerApi] = useVbenDrawer({
  connectedComponent: ExportRecordDrawer,
});

// 以当前筛选快照发起导出（预检 400 超限/409 进行中文案直出），成功后打开记录抽屉
async function handleExport() {
  try {
    await createExport({
      activityCode: activityCode.value,
      filterJson: lastQueryJson.value,
    });
    notification.success({ message: $t('page.dat.export.created') });
  } catch (error: any) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.create_failed')),
    });
    return;
  }
  exportDrawerApi.open();
}

// ============ 工具栏交互 ============

// 排序切换（签到时间/筛查时间倒序）
function handleSortChange(value: 'created' | 'screened') {
  sortBy.value = value;
  gridApi.reload();
}

// ============ 行内入口 ============

// 基础信息编辑抽屉（0005；关闭后刷新列表回显）
const [EditDrawer, editDrawerApi] = useVbenDrawer({
  connectedComponent: SubjectEditDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) gridApi.reload();
  },
});

function handleEdit(row: DatRow) {
  editDrawerApi.setData({ id: row.id });
  editDrawerApi.open();
}

// 答卷详情抽屉（只读，AC-07 无编辑入口）
const [AnswerDrawer, answerDrawerApi] = useVbenDrawer({
  connectedComponent: AnswerDetailDrawer,
});

function handleAnswerDetail(row: DatRow) {
  answerDrawerApi.setData({
    answers: row._answers ?? [],
    subjectNo: row.subjectNo,
  });
  answerDrawerApi.open();
}

// 检测录入整页（携带场次参数）
// 设备文件行内入口：跳转 DEV-05 既有视图并按受试记录过滤（AC-17 轻量集成）
function handleDeviceFiles(row: DatRow) {
  router.push({
    name: 'DeviceFileManagement',
    query: { subjectRecordId: String(row.id) },
  });
}

function handleEntry(row: DatRow) {
  router.push({
    name: 'DatTestEntry',
    params: { id: String(row.id) },
    query: { activityCode: activityCode.value },
  });
}

onMounted(async () => {
  await loadSessions();
  await loadBinding();
  await gridApi.reload();
  loaded.value = true;
});
</script>

<template>
  <Page auto-content-height content-class="flex flex-col">
    <!-- 无任何场次：空态提示，不报错（PRD §5.1 异常口径） -->
    <a-empty
      v-if="loaded && sessions.length === 0"
      :description="$t('page.dat.session.empty')"
      class="mt-16"
    />
    <!-- 场次头部行：左=场次选择+绑定状态，右=导出入口（同一行对齐，窄屏整簇折行） -->
    <div
      v-show="showWorkbench"
      class="bg-card mb-2 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-md px-4 py-3"
    >
      <SessionBar
        :activity-code="activityCode"
        :binding="binding"
        :sessions="sessions"
        @bind="handleBind"
        @change="handleSessionChange"
        @refresh="loadSessions"
      />
      <!-- 导出（当前筛选快照，popconfirm 确认明文全列）+ 导出记录抽屉入口 -->
      <div class="flex items-center gap-2">
        <a-popconfirm
          :cancel-text="$t('ui.button.cancel')"
          :ok-text="$t('ui.button.ok')"
          :title="$t('page.dat.export.confirmTip')"
          @confirm="handleExport"
        >
          <a-button type="primary">
            {{ $t('page.dat.export.button') }}
          </a-button>
        </a-popconfirm>
        <a-button @click="exportDrawerApi.open()">
          {{ $t('page.dat.export.records') }}
        </a-button>
      </div>
    </div>
    <!-- 网格占用剩余高度（Page 内容为 flex 列，min-h-0 保证内部虚拟滚动正确计高） -->
    <div v-show="showWorkbench" class="min-h-0 flex-1">
      <Grid :table-title="$t('page.dat.moduleName')">
        <template #toolbar-tools>
          <!-- 排序切换 -->
          <a-select
            :options="[
              { label: $t('page.dat.filter.sortByCreated'), value: 'created' },
              {
                label: $t('page.dat.filter.sortByScreened'),
                value: 'screened',
              },
            ]"
            :value="sortBy"
            class="mr-2 w-36"
            size="small"
            @change="(v: any) => handleSortChange(v)"
          />
        </template>
        <template #journeyStatus="{ row }">
          <a-tag :color="datJourneyStatusToColor(row.journeyStatus)">
            {{ datJourneyStatusToName(row.journeyStatus) }}
          </a-tag>
        </template>
        <template #acceptFollowUp="{ row }">
          {{
            row.acceptFollowUp == null
              ? $t('page.dat.editDrawer.unknownOption')
              : row.acceptFollowUp
                ? $t('enum.boolYesNo.true')
                : $t('enum.boolYesNo.false')
          }}
        </template>
        <!-- 行内入口：编辑(0005)/检测录入/答卷详情/设备文件(0008) -->
        <template #action="{ row }">
          <a-tooltip :title="$t('page.dat.action.edit')">
            <a-button
              :icon="h(LucideFilePenLine)"
              type="link"
              @click.stop="handleEdit(row)"
            />
          </a-tooltip>
          <a-tooltip :title="$t('page.dat.action.entry')">
            <a-button
              :icon="h(LucideNotebookPen)"
              type="link"
              @click.stop="handleEntry(row)"
            />
          </a-tooltip>
          <a-tooltip :title="$t('page.dat.action.answerDetail')">
            <a-button
              :icon="h(LucideFileText)"
              type="link"
              @click.stop="handleAnswerDetail(row)"
            />
          </a-tooltip>
          <a-tooltip
            :title="`${$t('page.dat.action.deviceFiles')}（${row._deviceFileCount ?? 0}）`"
          >
            <a-button
              :icon="h(LucideHardDrive)"
              type="link"
              @click.stop="handleDeviceFiles(row)"
            />
          </a-tooltip>
        </template>
      </Grid>
    </div>
    <BindDrawer />
    <AnswerDrawer />
    <EditDrawer />
    <ExportDrawer />
  </Page>
</template>
