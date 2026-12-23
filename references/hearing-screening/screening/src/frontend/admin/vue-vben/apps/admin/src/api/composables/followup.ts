/**
 * FOL 回访预约管理 — API Composables
 *
 * 接口契约：docs/modules/fol-api-and-sequence.md
 * 后端 FollowUpService 8 RPC：名单/详情/回访/改期/终止/重开/候选门店/核销码
 */
import type {
  folservicev1_SubjectJourney_EndReason as EndReason,
  folservicev1_CandidateStore,
  // FOL-06/M2 券发放
  folservicev1_CouponIssue,
  folservicev1_FollowUp,
  folservicev1_GetSubjectJourneyRequest,
  folservicev1_GetVerifyCodeRequest,
  folservicev1_IssuableCoupon,
  folservicev1_IssueCouponRequest,
  folservicev1_ListCandidateStoresRequest,
  folservicev1_ListCandidateStoresResponse,
  folservicev1_ListIssuableCouponsRequest,
  folservicev1_ListIssuableCouponsResponse,
  folservicev1_ListIssuedCouponsRequest,
  folservicev1_ListIssuedCouponsResponse,
  folservicev1_ListSubjectJourneyResponse,
  folservicev1_ReopenRequest,
  folservicev1_RescheduleRequest,
  folservicev1_SubjectJourney,
  folservicev1_SubjectJourneyDetail,
  folservicev1_SubjectJourneyListItem,
  folservicev1_TerminateRequest,
  folservicev1_VerifyCode,
  folservicev1_VisitRequest,
  folservicev1_VisitResponse,
  folservicev1_SubjectJourney_JourneyStatus as JourneyStatus,
  folservicev1_SubjectJourney_LastFollowupResult as LastFollowupResult,
  folservicev1_VerifyCodeStatus as VerifyCodeStatus,
  folservicev1_SubjectJourney_WillingToVisit as WillingToVisit,
} from '#/api/generated/admin/service/v1';

import {
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery } from '#/transport/rest';

// ==============================
// 旅程状态枚举工具（10 态，FOL 状态机设计 §3.1）
// ==============================

/** 旅程状态选项（供下拉/筛选用；颜色按 PRD §4.1 语义） */
export const journeyStatusList = [
  { label: '已登记', value: 'REGISTERED', color: 'default' },
  { label: '已填问卷', value: 'QUESTIONNAIRE_FILLED', color: 'cyan' },
  { label: '检测中', value: 'TESTING', color: 'processing' },
  { label: '检测完成', value: 'TEST_COMPLETED', color: 'blue' },
  { label: '报告已生成', value: 'REPORT_GENERATED', color: 'purple' },
  { label: '待回访', value: 'PENDING_FOLLOWUP', color: 'orange' },
  { label: '已预约', value: 'APPOINTED', color: 'geekblue' },
  { label: '已核销', value: 'VERIFIED', color: 'green' },
  { label: '已购机', value: 'PURCHASED', color: 'lime' },
  { label: '已结束', value: 'ENDED', color: 'red' },
] as const;

/** 按状态返回 Tag 颜色 */
export function journeyStatusToColor(
  status: JourneyStatus | string | undefined,
): string {
  const item = journeyStatusList.find((s) => s.value === status);
  return item?.color ?? 'default';
}

/** 按状态返回中文名 */
export function journeyStatusToName(
  status: JourneyStatus | string | undefined,
): string {
  const item = journeyStatusList.find((s) => s.value === status);
  return item?.label ?? '未知';
}

/** 核销码状态选项 */
export const verifyCodeStatusList = [
  { label: '未预约', value: 'NONE', color: 'default' },
  { label: '有效', value: 'ACTIVE', color: 'green' },
  { label: '已失效', value: 'INACTIVE', color: 'orange' },
  { label: '已核销', value: 'VERIFIED', color: 'blue' },
] as const;

/** 按核销码状态返回 Tag 颜色 */
export function verifyCodeStatusToColor(
  status: string | undefined | VerifyCodeStatus,
): string {
  const item = verifyCodeStatusList.find((s) => s.value === status);
  return item?.color ?? 'default';
}

/** 回访动作类型选项 */
export const followUpResultTypeList = [
  { label: '愿意到店', value: 'WILLING', color: 'green' },
  { label: '不愿到店', value: 'UNWILLING', color: 'red' },
  { label: '改期', value: 'RESCHEDULE', color: 'orange' },
  { label: '终止跟进', value: 'TERMINATE', color: 'default' },
  { label: '重新打开', value: 'REOPEN', color: 'blue' },
] as const;

/** 按回访动作返回中文名 */
export function followUpResultToName(t: string | undefined): string {
  const item = followUpResultTypeList.find((s) => s.value === t);
  return item?.label ?? '未知';
}

/** 最近回访结果选项（FOL-R03，跳过 TERMINATE/REOPEN） */
export const lastFollowupResultList = [
  { label: '愿意到店', value: 'WILLING', color: 'green' },
  { label: '不愿到店', value: 'UNWILLING', color: 'red' },
  { label: '改期', value: 'RESCHEDULE', color: 'orange' },
] as const;

/** 终止原因选项（FOL-R14） */
export const terminateReasonList = [
  { label: '爽约', value: 'NO_SHOW' },
  { label: '联系不上', value: 'UNREACHABLE' },
  { label: '自愿放弃', value: 'GIVE_UP' },
  { label: '其他', value: 'OTHER' },
] as const;

/** 重新打开目标状态选项（FOL-R15，改意愿场景） */
export const restoreToList = [
  { label: '恢复至待回访', value: 'RESTORE_PENDING_FOLLOWUP' },
  { label: '恢复至已预约', value: 'RESTORE_APPOINTED' },
] as const;

/** 意愿选项 */
export const willingToVisitList = [
  { label: '愿意到店', value: 'WILLING_VISIT' },
  { label: '不愿意到店', value: 'UNWILLING_VISIT' },
] as const;

// ==============================
// 查询缓存键（统一前缀 fol-，mutation invalidate 用）
// ==============================

const FOL_LIST_KEY = 'listFollowups';
const FOL_GET_KEY = 'getFollowup';
const FOL_QRCODE_KEY = 'getVerifyCode';
const FOL_STORES_KEY = 'listCandidateStores';

// ==============================
// 名单（FOL-01）
// ==============================

/** 待回访名单 — 组件内 hook */
export function useListFollowups(
  query: PaginationQuery,
  options?: UseQueryOptions<folservicev1_ListSubjectJourneyResponse, Error>,
) {
  return useQuery({
    queryKey: [FOL_LIST_KEY, query],
    queryFn: () => apiClient.followUpService.List(query.toRawParams()),
    ...options,
  });
}

/** 待回访名单 — 命令式（VxeGrid proxyConfig 用） */
export async function fetchListFollowups(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: [FOL_LIST_KEY, params],
    queryFn: () => apiClient.followUpService.List(params.toRawParams()),
    retry: 0,
    // 名单须实时反映回访/改期/终止结果：禁用新鲜期缓存
    staleTime: 0,
  });
}

// ==============================
// 详情（FOL-02）
// ==============================

/** 受试者详情 — 组件内 hook */
export function useGetFollowup(
  req: folservicev1_GetSubjectJourneyRequest,
  options?: UseQueryOptions<folservicev1_SubjectJourneyDetail, Error>,
) {
  return useQuery({
    queryKey: [FOL_GET_KEY, req],
    queryFn: () => apiClient.followUpService.Get(req),
    ...options,
  });
}

/** 受试者详情 — 命令式（抽屉内 loadDetail 用；乐观锁场景禁用缓存） */
export async function fetchFollowup(
  params: folservicev1_GetSubjectJourneyRequest,
) {
  return queryClient.fetchQuery({
    queryKey: [FOL_GET_KEY, params],
    queryFn: () => apiClient.followUpService.Get(params),
    retry: 0,
    staleTime: 0,
  });
}

// ==============================
// 回访原子事务（FOL-03/04/05）
// ==============================

/** 执行回访（意愿 + 预约门店/时间 + 核销码生成，原子事务，FOL-R37） */
export function useVisitFollowup(
  options?: UseMutationOptions<
    folservicev1_VisitResponse,
    Error,
    folservicev1_VisitRequest
  >,
) {
  return useMutation({
    mutationFn: (req: folservicev1_VisitRequest) =>
      apiClient.followUpService.Visit(req),
    ...options,
  });
}

// ==============================
// 改期（FOL-R12）
// ==============================

/** 改期（APPOINTED→APPOINTED，updateMask，核销码不变 FOL-R08） */
export function useRescheduleFollowup(
  options?: UseMutationOptions<object, Error, folservicev1_RescheduleRequest>,
) {
  return useMutation({
    mutationFn: (req: folservicev1_RescheduleRequest) =>
      apiClient.followUpService.Reschedule(req),
    ...options,
  });
}

// ==============================
// 终止跟进（FOL-R14）
// ==============================

/** 终止跟进（APPOINTED→ENDED+TERMINATED，核销码失效） */
export function useTerminateFollowup(
  options?: UseMutationOptions<object, Error, folservicev1_TerminateRequest>,
) {
  return useMutation({
    mutationFn: (req: folservicev1_TerminateRequest) =>
      apiClient.followUpService.Terminate(req),
    ...options,
  });
}

// ==============================
// 重新打开（FOL-R15）
// ==============================

/** 重新打开（ENDED→PENDING_FOLLOWUP/APPOINTED，含改意愿 restoreTo） */
export function useReopenFollowup(
  options?: UseMutationOptions<object, Error, folservicev1_ReopenRequest>,
) {
  return useMutation({
    mutationFn: (req: folservicev1_ReopenRequest) =>
      apiClient.followUpService.Reopen(req),
    ...options,
  });
}

// ==============================
// 协办门店候选（FOL-04，复用 ACT 协办门店）
// ==============================

/** 候选门店列表 — 组件内 hook */
export function useListCandidateStores(
  req: folservicev1_ListCandidateStoresRequest,
  options?: UseQueryOptions<folservicev1_ListCandidateStoresResponse, Error>,
) {
  return useQuery({
    queryKey: [FOL_STORES_KEY, req],
    queryFn: () => apiClient.followUpService.ListCandidateStores(req),
    ...options,
  });
}

/** 候选门店列表 — 命令式（回访抽屉内 loadStores 用） */
export async function fetchListCandidateStores(
  req: folservicev1_ListCandidateStoresRequest,
) {
  return queryClient.fetchQuery({
    queryKey: [FOL_STORES_KEY, req],
    queryFn: () => apiClient.followUpService.ListCandidateStores(req),
    retry: 0,
    staleTime: 0,
  });
}

// ==============================
// 核销码查看（FOL-R06/R09）
// ==============================

/** 核销码查看 — 组件内 hook */
export function useGetVerifyCode(
  req: folservicev1_GetVerifyCodeRequest,
  options?: UseQueryOptions<folservicev1_VerifyCode, Error>,
) {
  return useQuery({
    queryKey: [FOL_QRCODE_KEY, req],
    queryFn: () => apiClient.followUpService.GetVerifyCode(req),
    ...options,
  });
}

/** 核销码查看 — 命令式（弹窗内 loadQrCode 用；regenerateImage 场景禁用缓存） */
export async function fetchVerifyCode(
  params: folservicev1_GetVerifyCodeRequest,
) {
  return queryClient.fetchQuery({
    queryKey: [FOL_QRCODE_KEY, params],
    queryFn: () => apiClient.followUpService.GetVerifyCode(params),
    retry: 0,
    staleTime: 0,
  });
}

// ==============================
// 优惠券发放（FOL-06/M2，契约 §2.9~2.12）
// ==============================

const FOL_ISSUABLE_KEY = 'listIssuableCoupons';
const FOL_ISSUED_KEY = 'listIssuedCoupons';

/** 活动候选券列表 — 组件内 hook（FOL-06，§2.11） */
export function useListIssuableCoupons(
  req: folservicev1_ListIssuableCouponsRequest,
  options?: UseQueryOptions<folservicev1_ListIssuableCouponsResponse, Error>,
) {
  return useQuery({
    queryKey: [FOL_ISSUABLE_KEY, req],
    queryFn: () => apiClient.followUpService.ListIssuableCoupons(req),
    ...options,
  });
}

/** 活动候选券列表 — 命令式（抽屉内 loadIssuable 用；发放后须刷新，staleTime:0） */
export async function fetchListIssuableCoupons(
  req: folservicev1_ListIssuableCouponsRequest,
) {
  return queryClient.fetchQuery({
    queryKey: [FOL_ISSUABLE_KEY, req],
    queryFn: () => apiClient.followUpService.ListIssuableCoupons(req),
    retry: 0,
    staleTime: 0,
  });
}

/** 已发放券列表 — 组件内 hook（FOL-06，§2.10） */
export function useListIssuedCoupons(
  req: folservicev1_ListIssuedCouponsRequest,
  options?: UseQueryOptions<folservicev1_ListIssuedCouponsResponse, Error>,
) {
  return useQuery({
    queryKey: [FOL_ISSUED_KEY, req],
    queryFn: () => apiClient.followUpService.ListIssuedCoupons(req),
    ...options,
  });
}

/** 已发放券列表 — 命令式（抽屉内 loadIssued 用；发放后须刷新，staleTime:0） */
export async function fetchListIssuedCoupons(
  req: folservicev1_ListIssuedCouponsRequest,
) {
  return queryClient.fetchQuery({
    queryKey: [FOL_ISSUED_KEY, req],
    queryFn: () => apiClient.followUpService.ListIssuedCoupons(req),
    retry: 0,
    staleTime: 0,
  });
}

/** 发放优惠券（FOL-06，§2.9；行锁方案① + 有效期固化） */
export function useIssueCoupon(
  options?: UseMutationOptions<
    folservicev1_CouponIssue,
    Error,
    folservicev1_IssueCouponRequest
  >,
) {
  return useMutation({
    mutationFn: (req: folservicev1_IssueCouponRequest) =>
      apiClient.followUpService.IssueCoupon(req),
    ...options,
  });
}

// ==============================
// 券状态枚举工具（CouponIssue.status，3 态，契约 §2.13）
// ==============================

/** 券状态选项（ISSUED 已发放 / USED 已使用 / EXPIRED 已过期） */
export const couponStatusList = [
  { label: '已发放', value: 'ISSUED', color: 'green' },
  { label: '已使用', value: 'USED', color: 'blue' },
  { label: '已过期', value: 'EXPIRED', color: 'default' },
] as const;

/** 按券状态返回 Tag 颜色 */
export function couponStatusToColor(status: string | undefined): string {
  const item = couponStatusList.find((s) => s.value === status);
  return item?.color ?? 'default';
}

/** 按券状态返回中文名 */
export function couponStatusToName(status: string | undefined): string {
  const item = couponStatusList.find((s) => s.value === status);
  return item?.label ?? '未知';
}

// ==============================
// 类型重导出（views 直接 import，避免 views 直接依赖 generated）
// ==============================

export type {
  folservicev1_CandidateStore as CandidateStore,
  // FOL-06/M2 券发放
  folservicev1_CouponIssue as CouponIssue,
  folservicev1_FollowUp as FollowUp,
  folservicev1_IssuableCoupon as IssuableCoupon,
  folservicev1_SubjectJourney as SubjectJourney,
  folservicev1_SubjectJourneyDetail as SubjectJourneyDetail,
  folservicev1_SubjectJourneyListItem as SubjectJourneyListItem,
  folservicev1_VerifyCode as VerifyCode,
  folservicev1_VisitResponse as VisitResponse,
};

// 枚举值 + 请求类型供 views 构造参数
export type {
  EndReason,
  JourneyStatus,
  LastFollowupResult,
  VerifyCodeStatus,
  WillingToVisit,
};
