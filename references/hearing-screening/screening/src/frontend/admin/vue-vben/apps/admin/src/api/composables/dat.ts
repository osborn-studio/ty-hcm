/**
 * DAT 检测数据管理 hooks（计划 555193 任务 0002）
 * 契约唯一依据：docs/modules/dat-api-and-sequence.md
 * 覆盖：场次/受试记录（脱敏与明文双路由）/列结构与批量行数据/检测结果/场次-组合绑定/数据导出 + 枚举工具
 */
import type {
  screeningservicev1_BatchRowDataResponse,
  screeningservicev1_BatchSaveTestResultResponse,
  screeningservicev1_CompleteTestResponse,
  screeningservicev1_ExportStatus,
  screeningservicev1_ExportTask,
  screeningservicev1_Gender,
  screeningservicev1_GetSessionBindingResponse,
  screeningservicev1_JourneyStatus,
  screeningservicev1_ListColumnsResponse,
  screeningservicev1_ListExportTaskResponse,
  screeningservicev1_ListSessionResponse,
  screeningservicev1_ListSubjectRecordResponse,
  screeningservicev1_ListTestResultResponse,
  screeningservicev1_MissingReason,
  screeningservicev1_ResultSource,
  screeningservicev1_SaveResultItem,
  screeningservicev1_SessionComboBinding,
  screeningservicev1_SubjectRecord,
} from '#/api/generated/admin/service/v1';

import { computed } from 'vue';

import { i18n } from '@vben/locales';

import {
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

const t = i18n.global.t;

// ==============================
// 场次（DAT-01/02）
// ==============================

// 场次清单（服务端已按 6 个月窗过滤、开始日期倒序；无分页）
export async function fetchListDatSessions(): Promise<screeningservicev1_ListSessionResponse> {
  return queryClient.fetchQuery({
    queryKey: ['listDatSessions'],
    queryFn: () => apiClient.datSubjectService.ListSessions({}),
    retry: 0,
    staleTime: 0,
  });
}

// ==============================
// 受试记录（DAT-01/03/05，脱敏与明文双路由）
// ==============================

// 分页查询受试记录（默认脱敏）— 组件内 hook
export function useListDatSubjects(
  query: PaginationQuery,
  options?: UseQueryOptions<
    screeningservicev1_ListSubjectRecordResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['listDatSubjects', query],
    queryFn: () => apiClient.datSubjectService.List(query.toRawParams()),
    ...options,
  });
}

// 分页查询受试记录（默认脱敏）— Grid/外部调用（列表刷新须即时，禁缓存）
export async function fetchListDatSubjects(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listDatSubjects', params],
    queryFn: () => apiClient.datSubjectService.List(params.toRawParams()),
    retry: 0,
    staleTime: 0,
  });
}

// 分页查询受试记录（明文，独立路由；服务端每次调用写数据访问审计）
export async function fetchListDatSubjectsPlain(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listDatSubjectsPlain', params],
    queryFn: () => apiClient.datSubjectService.ListPlain(params.toRawParams()),
    retry: 0,
    staleTime: 0,
  });
}

// 受试记录详情（默认脱敏；录入页头部信息条用）
export async function fetchDatSubject(
  id: number,
): Promise<screeningservicev1_SubjectRecord> {
  return queryClient.fetchQuery({
    queryKey: ['getDatSubject', id],
    queryFn: () => apiClient.datSubjectService.Get({ id }),
    retry: 0,
    staleTime: 0,
  });
}

// 受试记录详情（明文；编辑抽屉预填用，服务端写数据访问审计）
export async function fetchDatSubjectPlain(
  id: number,
): Promise<screeningservicev1_SubjectRecord> {
  return queryClient.fetchQuery({
    queryKey: ['getDatSubjectPlain', id],
    queryFn: () => apiClient.datSubjectService.GetPlain({ id }),
    retry: 0,
    staleTime: 0,
  });
}

// 编辑基础信息（白名单 5 字段；updateMask 仅含变化字段；lockVersion 乐观锁）
export function useUpdateDatSubject(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; lockVersion: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, lockVersion, values }) =>
      apiClient.datSubjectService.Update({
        id,
        data: { ...values } as any,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
        lockVersion,
      }),
    ...options,
  });
}

// 完成检测（SM-02；幂等短路先于乐观锁，重复提交不误报冲突）
export function useCompleteDatTest(
  options?: UseMutationOptions<
    screeningservicev1_CompleteTestResponse,
    Error,
    { id: number; lockVersion: number }
  >,
) {
  return useMutation({
    mutationFn: ({ id, lockVersion }) =>
      apiClient.datSubjectService.CompleteTest({ id, lockVersion }),
    ...options,
  });
}

// ==============================
// 列结构与批量行数据（DAT-05 九分组装配，契约 §3.5）
// ==============================

// 九分组列结构（与导出 xlsx 同源；场次切换/绑定变更后重取，禁缓存）
export async function fetchDatColumns(
  activityCode: string,
): Promise<screeningservicev1_ListColumnsResponse> {
  return queryClient.fetchQuery({
    queryKey: ['datColumns', activityCode],
    queryFn: () => apiClient.datSubjectService.ListColumns({ activityCode }),
    retry: 0,
    staleTime: 0,
  });
}

// 批量行数据（本页 ids ≤100；答卷单元格/检测结果/设备文件数，禁逐行 N+1）
export async function fetchDatRowData(
  subjectIds: number[],
): Promise<screeningservicev1_BatchRowDataResponse> {
  return queryClient.fetchQuery({
    queryKey: ['datRowData', subjectIds],
    queryFn: () => apiClient.datTestResultService.BatchRowData({ subjectIds }),
    retry: 0,
    staleTime: 0,
  });
}

// ==============================
// 检测结果（DAT-03 检测录入页）
// ==============================

// 按受试记录查全部检测结果（录入页预填；保存后重取呈现 PTA 重算值）
export async function fetchListDatResults(
  subjectId: number,
): Promise<screeningservicev1_ListTestResultResponse> {
  return queryClient.fetchQuery({
    queryKey: ['listDatResults', subjectId],
    queryFn: () => apiClient.datTestResultService.ListBySubject({ subjectId }),
    retry: 0,
    staleTime: 0,
  });
}

// 批量保存检测结果（comboId 防中途换绑；lockVersion 乐观锁；服务端校验矩阵）
export function useBatchSaveDatResults(
  options?: UseMutationOptions<
    screeningservicev1_BatchSaveTestResultResponse,
    Error,
    {
      comboId: number;
      items: screeningservicev1_SaveResultItem[];
      lockVersion: number;
      subjectId: number;
    }
  >,
) {
  return useMutation({
    mutationFn: ({ comboId, items, lockVersion, subjectId }) =>
      apiClient.datTestResultService.BatchSave({
        subjectId,
        comboId,
        lockVersion,
        items,
      }),
    ...options,
  });
}

// ==============================
// 场次-组合绑定（支撑能力，ACT 落地后废弃）
// ==============================

// 查询场次绑定（未绑定返回空 binding，非 404）
export async function fetchDatSessionBinding(
  activityCode: string,
): Promise<screeningservicev1_GetSessionBindingResponse> {
  return queryClient.fetchQuery({
    queryKey: ['datSessionBinding', activityCode],
    queryFn: () => apiClient.datSessionBindingService.Get({ activityCode }),
    retry: 0,
    staleTime: 0,
  });
}

// 绑定/换绑测试组合（同组合重绑幂等；错误文案直接展示响应 message）
export function useBindDatSessionCombo(
  options?: UseMutationOptions<
    screeningservicev1_SessionComboBinding,
    Error,
    { activityCode: string; comboId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ activityCode, comboId }) =>
      apiClient.datSessionBindingService.Bind({ activityCode, comboId }),
    ...options,
  });
}

// ==============================
// 数据导出（DAT-04）
// ==============================

// 创建导出任务（filterJson=列表当前 query DSL 快照；400 超限/409 进行中）
export function useCreateDatExport(
  options?: UseMutationOptions<
    { id?: number },
    Error,
    { activityCode: string; filterJson?: string }
  >,
) {
  return useMutation({
    mutationFn: ({ activityCode, filterJson }) =>
      apiClient.datExportService.Create({ activityCode, filterJson }),
    ...options,
  });
}

// 分页查询导出任务（仅本人）— 组件内 hook（轮询由调用方 refetchInterval 控制）
export function useListDatExports(
  query: PaginationQuery,
  options?: UseQueryOptions<screeningservicev1_ListExportTaskResponse, Error>,
) {
  return useQuery({
    queryKey: ['listDatExports', query],
    queryFn: () => apiClient.datExportService.List(query.toRawParams()),
    ...options,
  });
}

// 分页查询导出任务（仅本人）— 外部调用
export async function fetchListDatExports(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listDatExports', params],
    queryFn: () => apiClient.datExportService.List(params.toRawParams()),
    retry: 0,
    staleTime: 0,
  });
}

// 导出任务详情（下载前取新鲜 downloadUrl，15 分钟预签名即取即开）
export async function fetchDatExport(
  id: number,
): Promise<screeningservicev1_ExportTask> {
  return queryClient.fetchQuery({
    queryKey: ['getDatExport', id],
    queryFn: () => apiClient.datExportService.Get({ id }),
    retry: 0,
    staleTime: 0,
  });
}

// ==============================
// 枚举与工具函数（值集严格对齐契约 §2；dat 前缀防与 user 等模块符号冲突）
// ==============================

// 旅程状态本期可达四态（过滤下拉用；占位态不进过滤项）
export const datJourneyStatusList = computed(() => [
  { value: 'REGISTERED', label: t('enum.dat.journeyStatus.REGISTERED') },
  { value: 'SURVEYED', label: t('enum.dat.journeyStatus.SURVEYED') },
  { value: 'TESTING', label: t('enum.dat.journeyStatus.TESTING') },
  { value: 'TESTED', label: t('enum.dat.journeyStatus.TESTED') },
]);

// 旅程状态十态全集文案（含占位态，列表标签用）
export function datJourneyStatusToName(
  status?: screeningservicev1_JourneyStatus,
) {
  if (!status || status === 'JOURNEY_STATUS_UNSPECIFIED') return '';
  return t(`enum.dat.journeyStatus.${status}`);
}

// 旅程状态配色（可达四态区分；占位态统一浅灰）
const DAT_JOURNEY_COLOR_MAP: Record<string, string> = {
  REGISTERED: '#86909C',
  SURVEYED: '#1677FF',
  TESTING: '#FAAD14',
  TESTED: '#52C41A',
  // RPT 模块接力态(计划 529525:报告已生成)
  REPORTED: '#13C2C2',
  DEFAULT: '#C9CDD4',
};

export function datJourneyStatusToColor(
  status?: screeningservicev1_JourneyStatus,
) {
  return (
    DAT_JOURNEY_COLOR_MAP[status as string] ??
    DAT_JOURNEY_COLOR_MAP.DEFAULT ??
    '#C9CDD4'
  );
}

// 性别（过滤/编辑表单用；user 模块已有 genderList，故加 dat 前缀）
export const datGenderList = computed(() => [
  { value: 'MALE', label: t('enum.dat.gender.MALE') },
  { value: 'FEMALE', label: t('enum.dat.gender.FEMALE') },
  { value: 'UNKNOWN', label: t('enum.dat.gender.UNKNOWN') },
]);

export function datGenderToName(gender?: screeningservicev1_Gender) {
  if (!gender || gender === 'GENDER_UNSPECIFIED') return '';
  return t(`enum.dat.gender.${gender}`);
}

// 缺测原因（录入页缺测下拉）
export const datMissingReasonList = computed(() => [
  { value: 'REFUSED', label: t('enum.dat.missingReason.REFUSED') },
  { value: 'DEVICE_FAULT', label: t('enum.dat.missingReason.DEVICE_FAULT') },
  { value: 'OTHER', label: t('enum.dat.missingReason.OTHER') },
]);

export function datMissingReasonToName(
  reason?: screeningservicev1_MissingReason,
) {
  if (!reason || reason === 'MISSING_REASON_UNSPECIFIED') return '';
  return t(`enum.dat.missingReason.${reason}`);
}

// 结果来源（录入页来源标签）
export function datResultSourceToName(
  source?: screeningservicev1_ResultSource,
) {
  if (!source || source === 'RESULT_SOURCE_UNSPECIFIED') return '';
  return t(`enum.dat.resultSource.${source}`);
}

// 导出任务状态
export const datExportStatusList = computed(() => [
  { value: 'PENDING', label: t('enum.dat.exportStatus.PENDING') },
  { value: 'RUNNING', label: t('enum.dat.exportStatus.RUNNING') },
  { value: 'SUCCEEDED', label: t('enum.dat.exportStatus.SUCCEEDED') },
  { value: 'FAILED', label: t('enum.dat.exportStatus.FAILED') },
]);

export function datExportStatusToName(
  status?: screeningservicev1_ExportStatus,
) {
  if (!status || status === 'EXPORT_STATUS_UNSPECIFIED') return '';
  return t(`enum.dat.exportStatus.${status}`);
}

const DAT_EXPORT_COLOR_MAP: Record<string, string> = {
  PENDING: '#86909C',
  RUNNING: '#1677FF',
  SUCCEEDED: '#52C41A',
  FAILED: '#F53F3F',
  DEFAULT: '#C9CDD4',
};

export function datExportStatusToColor(
  status?: screeningservicev1_ExportStatus,
) {
  return (
    DAT_EXPORT_COLOR_MAP[status as string] ??
    DAT_EXPORT_COLOR_MAP.DEFAULT ??
    '#C9CDD4'
  );
}

// 是否接受回访三态文案（true/false/undefined → 是/否/—）
export function datAcceptFollowUpToName(accept?: boolean) {
  if (accept === undefined || accept === null) return '—';
  return accept
    ? t('enum.dat.acceptFollowUp.YES')
    : t('enum.dat.acceptFollowUp.NO');
}
