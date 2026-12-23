<script lang="ts" setup>
import type { ReportRow } from './data';

import type { screeningservicev1_SessionInfo } from '#/api';

import { h, onMounted, ref } from 'vue';

import { Page, useVbenDrawer, useVbenModal } from '@vben/common-ui';
import { LucideDownload, LucideEye, LucideInfo } from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid, type VxeGridProps } from '#/adapter/vxe-table';
import {
  datJourneyStatusToColor,
  datJourneyStatusToName,
  downloadReportPdf,
  fetchListDatSessions,
  fetchListReportRows,
  PaginationQuery,
  reportStatusToColor,
  reportStatusToName,
  useGenerateReport,
} from '#/api';

import { toDisplayText } from '../../_shared/subject-info/helpers';
import { reportFormOptions, reportGridColumns } from './data';
import PdfPreviewModal from './pdf-preview-modal.vue';
import ReportDetailDrawer from './report-detail-drawer.vue';

// PDF 报告检索页(计划 529525 任务 0003,契约 §2.1/PRD RPT-R20~R23):
// 受试记录主行(状态≥检测完成)左连最新报告;场次页头选择(对齐 DAT 范式),
// 过滤键经 PaginationQuery.formValues 进 query JSON。

// ============ 场次选择(页头承载,必选) ============

// 场次清单与当前选中(服务端已按 6 个月窗过滤、开始日期倒序)
const sessions = ref<screeningservicev1_SessionInfo[]>([]);
const activityCode = ref<string>('');
const loaded = ref(false);

// ============ 列表(过滤键转换) ============

// RangePicker 值([dayjs,dayjs])拆为契约 screened_from/screened_to(RFC3339,含当日边界)
function buildQueryValues(formValues: Record<string, any>) {
  const { screenedRange, ...rest } = formValues ?? {};
  const values: Record<string, any> = {
    ...rest,
    activity_code: activityCode.value,
  };
  // 时间窗:起=当日 00:00,止=当日 23:59:59.999(缺省交后端默认 6 个月窗)
  if (Array.isArray(screenedRange) && screenedRange[0] && screenedRange[1]) {
    values.screened_from = screenedRange[0].startOf('day').toISOString();
    values.screened_to = screenedRange[1].endOf('day').toISOString();
  }
  return values;
}

const gridOptions: VxeGridProps<ReportRow> = {
  toolbarConfig: { custom: true, refresh: true, zoom: true },
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      // 场次未就绪时短路空页(场次为必选过滤,契约 §2.1)
      query: async ({ page }, formValues) => {
        if (!activityCode.value) {
          return { items: [], total: 0 };
        }
        try {
          return await fetchListReportRows(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: buildQueryValues(formValues),
            }),
          );
        } catch (error: any) {
          // 后端校验文案透出(如"查询时间范围超出最近 6 个月",AC-16)
          notification.error({
            message: error?.message ?? $t('ui.notification.operation_failed'),
          });
          return { items: [], total: 0 };
        }
      },
    },
  },
  columns: reportGridColumns,
};

const [Grid, gridApi] = useVbenVxeGrid({
  formOptions: reportFormOptions,
  gridOptions,
});

// 场次清单加载:默认选中最近开始场次;选中项过期消失时回落首项。
// 场次就绪后重查列表——网格初始自动查询早于场次加载,首查被空场次短路。
async function loadSessions() {
  const resp = await fetchListDatSessions();
  sessions.value = resp.items ?? [];
  const codes = new Set(sessions.value.map((s) => s.activityCode));
  if (!activityCode.value || !codes.has(activityCode.value)) {
    activityCode.value = sessions.value[0]?.activityCode ?? '';
  }
  loaded.value = true;
  if (activityCode.value) {
    await gridApi.reload();
  }
}

// 切换场次后重查列表
async function handleSessionChange(code: string) {
  activityCode.value = code;
  await gridApi.reload();
}

// 最新报告状态展示串:已生成附版本号(如 已生成 v2),未生成行显示 NONE 文案
function latestStatusText(row: ReportRow) {
  const latest = row.latestReport;
  if (!latest) {
    return reportStatusToName('NONE');
  }
  const name = reportStatusToName(latest.status);
  return latest.status === 'SUCCEEDED' ? `${name} v${latest.version}` : name;
}

// 最新报告状态配色(未生成走 NONE 灰)
function latestStatusColor(row: ReportRow) {
  return reportStatusToColor(row.latestReport?.status ?? 'NONE');
}

// ============ 报告详情抽屉(任务 0004) ============

const [DetailDrawer, detailDrawerApi] = useVbenDrawer({
  connectedComponent: ReportDetailDrawer,
});

// 打开报告详情(汇总实时视图 + 版本历史)
function handleDetail(row: ReportRow) {
  detailDrawerApi.setData({ subjectRecordId: row.subjectRecordId });
  detailDrawerApi.open();
}

// ============ 生成操作闭环(任务 0005,契约 §2.3) ============

const { mutateAsync: generateReport } = useGenerateReport();

// 行级生成按钮文案:未生成→生成报告 / 最新失败→重试 / 有成功版本→重新生成
function generateLabel(row: ReportRow) {
  if (!row.latestReport) {
    return $t('page.report.action.generate');
  }
  if (row.latestReport.status === 'FAILED') {
    return $t('page.report.action.retry');
  }
  return $t('page.report.action.regenerate');
}

// 生成确认文案(重新生成提示新版本号)
function generateConfirm(row: ReportRow) {
  if (!row.latestReport) {
    return $t('page.report.confirm.generate');
  }
  if (row.latestReport.status === 'FAILED') {
    return $t('page.report.confirm.retry');
  }
  return $t('page.report.confirm.regenerate', {
    version: (row.latestReport.version ?? 0) + 1,
  });
}

// 是否展示生成类按钮(生成中隐藏,互斥由后端 409 兜底)
function canGenerate(row: ReportRow) {
  return row.latestReport?.status !== 'GENERATING';
}

// 触发生成:成功提示后延时 4s 刷新一次(对齐 reparse 范式,不做长轮询);
// 失败(如 409 生成中/400 未完成检测)透出后端文案
async function handleGenerate(row: ReportRow) {
  try {
    await generateReport({ subjectRecordId: row.subjectRecordId ?? 0 });
    notification.success({
      message: $t('page.report.text.generateSubmitted'),
    });
    setTimeout(() => gridApi.reload(), 4000);
  } catch (error: any) {
    notification.error({
      message: error?.message ?? $t('ui.notification.operation_failed'),
    });
  }
}

// ============ 预览/下载(blob 通道,任务 0005) ============

const [PreviewModal, previewModalApi] = useVbenModal({
  connectedComponent: PdfPreviewModal,
});

// 打开预览弹窗(默认目标=最新已生成版本)
function openPreview(reportId?: number, fileName?: string) {
  if (!reportId) return;
  previewModalApi.setData({ reportId, fileName: fileName ?? '' });
  previewModalApi.open();
}

// 下载(行级 loading 防重复点击;失败优先透出后端文案,补齐 GAP-2)
const downloadingIds = ref<Set<number>>(new Set());
async function handleDownload(reportId?: number, fileName?: string) {
  if (!reportId || downloadingIds.value.has(reportId)) return;
  downloadingIds.value.add(reportId);
  try {
    await downloadReportPdf(reportId, fileName ?? `report_${reportId}.pdf`);
  } catch (error: any) {
    // 后端具体文案优先(如"报告文件缺失，请重新生成",契约 §2.5)
    notification.error({
      message: error?.message ?? $t('ui.notification.download_failed'),
    });
  } finally {
    downloadingIds.value.delete(reportId);
  }
}

// 列表行默认目标文件名(契约 fileName 缺省时按约定拼接)
function rowFileName(row: ReportRow) {
  return `${row.subjectNo}_${activityCode.value}_v${row.latestSucceededVersion ?? 1}.pdf`;
}

// 版本区预览/下载(详情抽屉 emit,统一同一通道)
function handleVersionPreview(report: any) {
  openPreview(report?.id, report?.fileName);
}
function handleVersionDownload(report: any) {
  handleDownload(report?.id, report?.fileName);
}

onMounted(loadSessions);
</script>

<template>
  <Page auto-content-height content-class="flex flex-col">
    <!-- 无任何场次:空态提示不报错(对齐 DAT 口径) -->
    <a-empty
      v-if="loaded && sessions.length === 0"
      :description="$t('page.dat.session.empty')"
      class="mt-16"
    />
    <template v-else>
      <!-- 场次头部行:场次为必选过滤,选择器独立于搜索表单(对齐 DAT 范式) -->
      <div
        class="bg-card mb-2 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-md px-4 py-3"
      >
        <span class="text-sm font-medium">{{ $t('page.report.session') }}</span>
        <a-select
          :value="activityCode"
          :options="
            sessions.map((s) => ({
              value: s.activityCode,
              label: s.name || s.activityCode,
            }))
          "
          class="min-w-64"
          show-search
          @change="handleSessionChange"
        />
      </div>
      <Grid :table-title="$t('menu.report.pdfReport')">
        <!-- 姓名为空时保留表格单元格，不渲染占位文本。 -->
        <template #name="{ row }">
          <span>{{ toDisplayText(row.name) }}</span>
        </template>
        <!-- 旅程状态 Tag(复用 DAT 枚举工具,REPORTED 青色) -->
        <template #journey="{ row }">
          <a-tag :color="datJourneyStatusToColor(row.journeyStatus)">
            {{ datJourneyStatusToName(row.journeyStatus) }}
          </a-tag>
        </template>
        <!-- 最新报告状态 Tag:失败行 tooltip 展示失败原因 -->
        <template #reportStatus="{ row }">
          <a-tooltip
            v-if="row.latestReport?.status === 'FAILED'"
            :title="row.latestReport?.errorMessage"
          >
            <a-tag :color="latestStatusColor(row)">
              {{ latestStatusText(row) }}
            </a-tag>
          </a-tooltip>
          <a-tag v-else :color="latestStatusColor(row)">
            {{ latestStatusText(row) }}
          </a-tag>
        </template>
        <!-- 操作列:详情 / 生成类(状态联动) / 预览 / 下载 -->
        <template #action="{ row }">
          <!-- flex 垂直居中:生成类为文字按钮,与图标按钮基线不同,行内排布会错位 -->
          <div class="flex items-center justify-center">
            <a-button
              :icon="h(LucideInfo)"
              :title="$t('page.report.action.detail')"
              type="link"
              @click.stop="handleDetail(row)"
            />
            <a-popconfirm
              v-if="canGenerate(row)"
              :cancel-text="$t('ui.button.cancel')"
              :ok-text="$t('ui.button.ok')"
              :title="generateConfirm(row)"
              @confirm="handleGenerate(row)"
            >
              <a-button type="link">{{ generateLabel(row) }}</a-button>
            </a-popconfirm>
            <!-- 无成功版本置灰可见(PRD §5.2 异常处理口径,补齐 GAP-3) -->
            <a-button
              :disabled="!row.latestSucceededReportId"
              :icon="h(LucideEye)"
              :title="$t('page.report.action.preview')"
              type="link"
              @click.stop="
                openPreview(row.latestSucceededReportId, rowFileName(row))
              "
            />
            <a-button
              :disabled="!row.latestSucceededReportId"
              :icon="h(LucideDownload)"
              :loading="
                !!row.latestSucceededReportId &&
                downloadingIds.has(row.latestSucceededReportId)
              "
              :title="$t('page.report.action.download')"
              type="link"
              @click.stop="
                handleDownload(row.latestSucceededReportId, rowFileName(row))
              "
            />
          </div>
        </template>
      </Grid>
      <DetailDrawer
        @download="handleVersionDownload"
        @preview="handleVersionPreview"
      />
      <PreviewModal />
    </template>
  </Page>
</template>
