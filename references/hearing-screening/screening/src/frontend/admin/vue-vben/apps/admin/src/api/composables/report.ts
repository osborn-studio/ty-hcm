import type {
  screeningservicev1_GenerateRptReportResponse,
  screeningservicev1_ListRptReportRowResponse,
  screeningservicev1_ListRptReportVersionResponse,
  screeningservicev1_RptReportSummary,
} from '#/api/generated/admin/service/v1';

import { computed } from 'vue';

import { i18n } from '@vben/locales';

import { useMutation, type UseMutationOptions } from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery, RequestClient } from '#/transport/rest';

const t = i18n.global.t;

// ==============================
// 检测报告 (RptReport) — RPT-02/03(计划 529525 任务 0001)
// 接口契约:docs/modules/rpt-api-and-sequence.md
// ==============================

// 命令式拉取报告列表(VxeGrid proxyConfig 用;过滤键 activity_code/keyword/
// screened_from/screened_to/report_status 经 PaginationQuery.formValues 进 query JSON)
export async function fetchListReportRows(
  params: PaginationQuery,
): Promise<screeningservicev1_ListRptReportRowResponse> {
  return queryClient.fetchQuery({
    queryKey: ['listReportRows', params],
    queryFn: () => apiClient.rptReportService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

// 命令式拉取版本历史(详情抽屉 PDF 版本区用)
export async function fetchListReportVersions(
  subjectRecordId: number,
): Promise<screeningservicev1_ListRptReportVersionResponse> {
  return queryClient.fetchQuery({
    queryKey: ['listReportVersions', subjectRecordId],
    queryFn: () => apiClient.rptReportService.ListVersions({ subjectRecordId }),
    staleTime: 0,
    retry: 0,
  });
}

// 命令式拉取报告内容汇总(详情抽屉三部分+结论实时视图)
export async function fetchReportSummary(
  subjectRecordId: number,
): Promise<screeningservicev1_RptReportSummary> {
  return queryClient.fetchQuery({
    queryKey: ['getReportSummary', subjectRecordId],
    queryFn: () => apiClient.rptReportService.GetSummary({ subjectRecordId }),
    staleTime: 0,
    retry: 0,
  });
}

// 生成/重新生成/失败重试(语义由后端按最新版本状态分派;异步 Asynq,触发后延时刷新)
export function useGenerateReport(
  options?: UseMutationOptions<
    screeningservicev1_GenerateRptReportResponse,
    Error,
    { subjectRecordId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ subjectRecordId }: { subjectRecordId: number }) =>
      apiClient.rptReportService.Generate({ subjectRecordId }),
    ...options,
  });
}

// ==============================
// PDF 文件流(blob,不走 apiClient unary;JWT 由 transport 自动注入,禁裸链)
// ==============================

// 拉取 PDF blob(预览弹窗用:URL.createObjectURL + iframe 内嵌)
export async function fetchReportPdfBlob(reportId: number): Promise<Blob> {
  const response = await RequestClient.getInstance().download(
    `admin/v1/reports/${reportId}/download`,
  );
  return response.data;
}

// 下载 PDF 附件:文件名优先取响应头 RFC5987,缺失用 fallbackName(契约 §2.5)
export async function downloadReportPdf(
  reportId: number,
  fallbackName: string,
) {
  const response = await RequestClient.getInstance().download(
    `admin/v1/reports/${reportId}/download`,
  );
  const fileName =
    parseReportDispositionFileName(response.headers['content-disposition']) ||
    fallbackName;
  const objectUrl = URL.createObjectURL(response.data);
  try {
    const anchor = document.createElement('a');
    anchor.href = objectUrl;
    anchor.download = fileName;
    document.body.append(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}

// 从 Content-Disposition 解析文件名:优先 RFC5987 filename*=UTF-8''…,退化 filename="…"
function parseReportDispositionFileName(disposition?: string): string {
  if (!disposition) {
    return '';
  }
  const starMatch = disposition.match(/filename\*\s*=\s*utf-8''([^;]+)/i);
  if (starMatch?.[1]) {
    try {
      return decodeURIComponent(starMatch[1].trim());
    } catch {
      // 编码异常时退化到普通 filename
    }
  }
  const plainMatch = disposition.match(/filename\s*=\s*"?([^";]+)"?/i);
  return plainMatch?.[1]?.trim() ?? '';
}

// ==============================
// 状态/结论枚举工具(契约 §1:大写字符串枚举)
// ==============================

// 报告状态筛选项(NONE=未生成为前端合成过滤值,契约 §2.1)
const REPORT_STATUS_FILTERS = [
  'NONE',
  'GENERATING',
  'SUCCEEDED',
  'FAILED',
] as const;

export const reportStatusList = computed(() =>
  REPORT_STATUS_FILTERS.map((v) => ({
    value: v,
    label: t(`enum.report.status.${v}`),
  })),
);

// 报告版本状态名(列表/版本表 Tag 文案;NONE 供"未生成"行展示)
export function reportStatusToName(status?: string) {
  return status ? t(`enum.report.status.${status}`) : '';
}

// 报告版本状态色:未生成灰/生成中蓝/已生成绿/失败红
export function reportStatusToColor(status?: string) {
  switch (status) {
    case 'FAILED': {
      return '#FF4D4F';
    }
    case 'GENERATING': {
      return '#1677FF';
    }
    case 'NONE': {
      return '#86909C';
    }
    case 'SUCCEEDED': {
      return '#52C41A';
    }
    default: {
      return '#C9CDD4';
    }
  }
}

// 总体结论四态文案(verdict,契约 §2.4)
export function reportVerdictToName(verdict?: string) {
  return verdict ? t(`enum.report.verdict.${verdict}`) : '';
}

// 触发方式文案(版本表:自动/手动)
export function reportTriggerToName(trigger?: string) {
  return trigger ? t(`enum.report.trigger.${trigger}`) : '';
}
