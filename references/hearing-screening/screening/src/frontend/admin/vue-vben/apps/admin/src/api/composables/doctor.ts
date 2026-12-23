/**
 * Doctor 医生端 hooks（计划 367700 任务 0005）
 * 契约唯一依据：docs/design/modules/c-doctor/ + plans/367700-20260721-plan.md
 * 覆盖：工作台统计/受试者列表/HS 编号识别/检测数据保存/全量结果/完成检测
 */
import type {
  screeningservicev1_BatchSaveTestResultRequest,
  screeningservicev1_BatchSaveTestResultResponse,
  screeningservicev1_BindSubjectToActivityRequest,
  screeningservicev1_BindSubjectToActivityResponse,
  screeningservicev1_CompleteTestRequest,
  screeningservicev1_CompleteTestResponse,
  screeningservicev1_GetAllResultsRequest,
  screeningservicev1_GetAllResultsResponse,
  screeningservicev1_GetDashboardStatsRequest,
  screeningservicev1_GetDashboardStatsResponse,
  // 耳镜图片（计划 134054）
  screeningservicev1_GetOtoscopyImagesRequest,
  screeningservicev1_GetOtoscopyImagesResponse,
  screeningservicev1_GetSubjectRecordRequest,
  // 场次条目定义（计划 203834 任务 0013）
  screeningservicev1_GetSubjectTestItemsRequest,
  screeningservicev1_GetSubjectTestItemsResponse,
  screeningservicev1_GetTestTypesByComboIdRequest,
  screeningservicev1_GetTestTypesByComboIdResponse,
  // 活动适配改造（计划 614626）
  screeningservicev1_ListActivitiesRequest,
  screeningservicev1_ListActivitiesResponse,
  screeningservicev1_ListOtoscopyReportsRequest,
  screeningservicev1_ListOtoscopyReportsResponse,
  screeningservicev1_ListSubjectRecordResponse,
  screeningservicev1_ResolveBySubjectNoRequest,
  screeningservicev1_ResolveBySubjectNoResponse,
  screeningservicev1_SubjectRecord,
} from '#/api/generated/admin/service/v1';
import type { PaginationQuery } from '#/transport/rest';

import { computed, type MaybeRefOrGetter, toValue, unref } from 'vue';

import {
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { RequestClient } from '#/transport/rest';

// ==============================
// 工作台统计
// ==============================

// 工作台统计默认入参（不用对象字面量作默认参数：每次调用都会新建对象，
// 既触发 unicorn/no-object-as-default-parameter，也会让 queryKey 每次不同而反复失效）
const DEFAULT_DASHBOARD_STATS_REQUEST: screeningservicev1_GetDashboardStatsRequest =
  { activityCode: '' };

// 获取工作台统计（今日待检/已检/异常）
export function useGetDoctorDashboardStats(
  request?: screeningservicev1_GetDashboardStatsRequest,
  options?: UseQueryOptions<
    screeningservicev1_GetDashboardStatsResponse,
    Error
  >,
) {
  const req = request ?? DEFAULT_DASHBOARD_STATS_REQUEST;
  return useQuery({
    queryKey: ['doctorDashboardStats', req],
    queryFn: () => apiClient.doctorService.GetDashboardStats(req),
    ...options,
  });
}

// 组件外调用（Store/路由守卫）
export async function fetchDoctorDashboardStats(
  request?: screeningservicev1_GetDashboardStatsRequest,
) {
  const req = request ?? DEFAULT_DASHBOARD_STATS_REQUEST;
  return queryClient.fetchQuery({
    queryKey: ['doctorDashboardStats', req],
    queryFn: () => apiClient.doctorService.GetDashboardStats(req),
    retry: 0,
  });
}

// ==============================
// 受试者列表
// ==============================

// 分页查询受试者列表
export function useListDoctorSubjects(
  query: PaginationQuery,
  options?: UseQueryOptions<
    screeningservicev1_ListSubjectRecordResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['listDoctorSubjects', query],
    queryFn: () => apiClient.doctorService.ListSubjects(query.toRawParams()),
    ...options,
  });
}

// 组件外调用
export async function fetchListDoctorSubjects(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listDoctorSubjects', params],
    queryFn: () => apiClient.doctorService.ListSubjects(params.toRawParams()),
    retry: 0,
  });
}

// ==============================
// 受试者详情
// ==============================

// 获取受试者详情
export function useGetDoctorSubject(
  request: screeningservicev1_GetSubjectRecordRequest,
  options?: UseQueryOptions<screeningservicev1_SubjectRecord, Error>,
) {
  return useQuery({
    queryKey: ['getDoctorSubject', request],
    queryFn: () => apiClient.doctorService.GetSubject(request),
    enabled: !!request?.id,
    ...options,
  });
}

// 组件外调用
export async function fetchDoctorSubject(
  request: screeningservicev1_GetSubjectRecordRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getDoctorSubject', request],
    queryFn: () => apiClient.doctorService.GetSubject(request),
    retry: 0,
  });
}

// ==============================
// 按 HS 编号查找受试者
// ==============================

// 按 HS 编号查找受试者（扫码识别）
export function useResolveDoctorSubjectByNo(
  request: screeningservicev1_ResolveBySubjectNoRequest,
  options?: UseQueryOptions<
    screeningservicev1_ResolveBySubjectNoResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['resolveDoctorSubjectByNo', request],
    queryFn: () => apiClient.doctorService.ResolveBySubjectNo(request),
    enabled: !!request?.subjectNo,
    ...options,
  });
}

// 组件外调用
export async function fetchResolveDoctorSubjectByNo(
  request: screeningservicev1_ResolveBySubjectNoRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['resolveDoctorSubjectByNo', request],
    queryFn: () => apiClient.doctorService.ResolveBySubjectNo(request),
    retry: 0,
  });
}

// ==============================
// 保存检测数据
// ==============================

// 保存检测数据（批量）
export function useSaveDoctorTestResults(
  options?: UseMutationOptions<
    screeningservicev1_BatchSaveTestResultResponse,
    Error,
    screeningservicev1_BatchSaveTestResultRequest
  >,
) {
  return useMutation(() => {
    const optionSource = typeof options === 'function' ? options() : options;
    const mutationOptions = unref(optionSource);
    const onSuccess = unref(mutationOptions?.onSuccess);
    return {
      ...mutationOptions,
      mutationFn: (request: screeningservicev1_BatchSaveTestResultRequest) =>
        apiClient.doctorService.SaveTestResults(request),
      onSuccess: async (data, variables, onMutateResult, context) => {
        await invalidateDoctorResultQueries();
        await onSuccess?.(data, variables, onMutateResult, context);
      },
    };
  });
}

// 保存结果后使报告、详情和列表读取最新数据。
async function invalidateDoctorResultQueries(): Promise<void> {
  await Promise.all([
    queryClient.invalidateQueries({ queryKey: ['getDoctorAllResults'] }),
    queryClient.invalidateQueries({ queryKey: ['getDoctorSubject'] }),
    queryClient.invalidateQueries({ queryKey: ['listDoctorSubjects'] }),
  ]);
}

// ==============================
// 全量结果
// ==============================

// 获取全量检测结果
export function useGetDoctorAllResults(
  request: screeningservicev1_GetAllResultsRequest,
  options?: UseQueryOptions<screeningservicev1_GetAllResultsResponse, Error>,
) {
  return useQuery({
    queryKey: ['getDoctorAllResults', request],
    queryFn: () => apiClient.doctorService.GetAllResults(request),
    enabled: !!request?.subjectId,
    ...options,
  });
}

// 组件外调用
export async function fetchDoctorAllResults(
  request: screeningservicev1_GetAllResultsRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getDoctorAllResults', request],
    queryFn: () => apiClient.doctorService.GetAllResults(request),
    retry: 0,
  });
}

// ==============================
// 完成检测
// ==============================

// 完成检测（推进状态机）
export function useCompleteDoctorTest(
  options?: UseMutationOptions<
    screeningservicev1_CompleteTestResponse,
    Error,
    screeningservicev1_CompleteTestRequest
  >,
) {
  return useMutation({
    mutationFn: (request: screeningservicev1_CompleteTestRequest) =>
      apiClient.doctorService.CompleteTest(request),
    ...options,
  });
}

// ==============================
// 活动适配改造（计划 614626）
// ==============================

// 活动列表默认入参（同上：避免对象字面量作默认参数导致 queryKey 每次新建）
const DEFAULT_LIST_ACTIVITIES_REQUEST: screeningservicev1_ListActivitiesRequest =
  { statusFilter: [] };

// 获取医生可参与的活动列表
export function useGetDoctorActivities(
  request?: screeningservicev1_ListActivitiesRequest,
  options?: UseQueryOptions<screeningservicev1_ListActivitiesResponse, Error>,
) {
  const req = request ?? DEFAULT_LIST_ACTIVITIES_REQUEST;
  return useQuery({
    queryKey: ['doctorActivities', req],
    queryFn: () => apiClient.doctorService.ListActivities(req),
    ...options,
  });
}

// 根据测试组合 ID 获取检测项目类型
// ⚠️ request 接受 ref/computed/getter：调用方切换活动后 comboId 变化，queryKey 随之变化自动重查。
// 若调用方传入「解包后的值」（如 comboIdComputed.value），queryKey 会被永久锁死在首次取值上，
// 手工 refetch() 也只会用旧参数重放——这正是医生端工作台切活动不刷新的成因（计划 203834 任务 0004）。
export function useGetTestTypesByComboId(
  request: MaybeRefOrGetter<screeningservicev1_GetTestTypesByComboIdRequest>,
  options?: UseQueryOptions<
    screeningservicev1_GetTestTypesByComboIdResponse,
    Error
  >,
) {
  // 统一解包为 computed，兼容传入普通对象（toValue 对非 ref 原样返回）
  const req = computed(() => toValue(request));
  return useQuery({
    queryKey: ['testTypesByComboId', computed(() => req.value.comboId)],
    queryFn: () => apiClient.doctorService.GetTestTypesByComboId(req.value),
    // comboId 为 0（活动未配置测试组合/活动尚未加载）时不发请求，避免后端 400
    enabled: computed(() => !!req.value.comboId),
    ...options,
  });
}

// 获取本场次可录检测条目定义（计划 203834 任务 0013）
// 录入页据此动态渲染表单：itemId 与 comboId 均由服务端下发，前端不得自造。
export function useGetSubjectTestItems(
  request: MaybeRefOrGetter<screeningservicev1_GetSubjectTestItemsRequest>,
  options?: UseQueryOptions<
    screeningservicev1_GetSubjectTestItemsResponse,
    Error
  >,
) {
  // 统一解包为 computed，兼容传入普通对象（toValue 对非 ref 原样返回）
  const req = computed(() => toValue(request));
  return useQuery({
    queryKey: [
      'subjectTestItems',
      computed(() => req.value.subjectId),
      computed(() => req.value.typeCode),
    ],
    queryFn: () => apiClient.doctorService.GetSubjectTestItems(req.value),
    // subjectId 未就绪时不发请求，避免后端 400
    enabled: computed(() => !!req.value.subjectId),
    ...options,
  });
}

// 受试者绑定活动
export function useBindSubjectToActivity(
  options?: UseMutationOptions<
    screeningservicev1_BindSubjectToActivityResponse,
    Error,
    screeningservicev1_BindSubjectToActivityRequest
  >,
) {
  return useMutation({
    mutationFn: (request: screeningservicev1_BindSubjectToActivityRequest) =>
      apiClient.doctorService.BindSubjectToActivity(request),
    ...options,
  });
}

// ==============================
// 耳镜图片(计划 134054)
// ==============================

// ==============================
// 耳镜 PDF 报告存档（计划 203834 任务 0009）
// ==============================

// 单份耳镜 PDF 上限 10MB，与后端 otoscopyPDFMaxSize 一致
export const OTOSCOPY_PDF_MAX_SIZE = 10 * 1024 * 1024;

// 查询某受试记录的耳镜 PDF 存档列表（时间倒序）
export function useListOtoscopyReports(
  request: MaybeRefOrGetter<screeningservicev1_ListOtoscopyReportsRequest>,
  options?: UseQueryOptions<
    screeningservicev1_ListOtoscopyReportsResponse,
    Error
  >,
) {
  // 响应式解包：subjectId 变化即换 queryKey 自动重查
  const req = computed(() => toValue(request));
  return useQuery({
    queryKey: ['listOtoscopyReports', computed(() => req.value.subjectId)],
    queryFn: () => apiClient.doctorService.ListOtoscopyReports(req.value),
    enabled: computed(() => !!req.value.subjectId),
    ...options,
  });
}

// 上传耳镜 PDF。
// ⚠️ 走 multipart 直传，**不用**生成客户端的 UploadOtoscopyReport——
// 后端该路由是手动注册的 multipart handler，file 字段无法经 JSON body 传输。
export async function uploadOtoscopyReport(subjectId: number, file: File) {
  return RequestClient.getInstance().upload(
    `admin/v1/doctor/subjects/${subjectId}/otoscopy-reports`,
    { file, fileName: file.name, method: 'post' },
  );
}

// 获取耳镜图片列表(lazy-load)
export function useGetDoctorOtoscopyImages(
  request: screeningservicev1_GetOtoscopyImagesRequest,
  options?: UseQueryOptions<
    screeningservicev1_GetOtoscopyImagesResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['doctorOtoscopyImages', request.subjectId],
    queryFn: () => apiClient.doctorService.GetOtoscopyImages(request),
    enabled: !!request.subjectId,
    ...options,
  });
}
