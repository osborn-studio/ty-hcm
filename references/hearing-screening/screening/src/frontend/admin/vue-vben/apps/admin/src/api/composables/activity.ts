/**
 * ACT 听筛活动管理 — API Composables
 *
 * 接口契约：docs/modules/act-api-and-sequence.md
 * 后端 ActivityService 17 RPC：CRUD + 发布/关闭 + QR + 协办门店 + 快照 + 优惠券(M2)
 */
import type {
  actservicev1_Activity,
  actservicev1_Activity_Status as Activity_Status,
  actservicev1_ActivityCoupon,
  actservicev1_ActivityQrCode,
  actservicev1_ActivitySnapshot,
  actservicev1_AddActivityStoresRequest,
  actservicev1_CloseActivityRequest,
  actservicev1_CreateActivityCouponRequest,
  actservicev1_CreateActivityRequest,
  actservicev1_DeleteActivityCouponRequest,
  actservicev1_DeleteActivityRequest,
  actservicev1_GetActivityQrCodeRequest,
  actservicev1_GetActivityRequest,
  actservicev1_ListActivityCouponsRequest,
  actservicev1_ListActivityCouponsResponse,
  actservicev1_ListActivityStoresRequest,
  actservicev1_ListActivityStoresResponse,
  actservicev1_ListActivityResponse,
  actservicev1_PublishActivityRequest,
  actservicev1_PublishActivityResponse,
  actservicev1_RefreshActivityQrCodeRequest,
  actservicev1_RemoveActivityStoreRequest,
  actservicev1_UpdateActivityCouponRequest,
  actservicev1_UpdateActivityRequest,
  actservicev1_ViewActivitySnapshotRequest,
} from '#/api/generated/admin/service/v1';

import {
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery, makeUpdateMask } from '#/transport/rest';

// ==============================
// 活动状态枚举工具（ACT-R01 状态机）
// ==============================

/** 活动状态选项（供下拉/筛选用） */
export const activityStatusList = [
  { label: '草稿', value: 'DRAFT', color: 'default' },
  { label: '已发布', value: 'PUBLISHED', color: 'blue' },
  { label: '进行中', value: 'IN_PROGRESS', color: 'green' },
  { label: '已结束', value: 'ENDED', color: 'orange' },
  { label: '已关闭', value: 'CLOSED', color: 'red' },
] as const;

/** 按状态返回 Tag 颜色 */
export function activityStatusToColor(
  status: Activity_Status | string | undefined,
): string {
  const item = activityStatusList.find((s) => s.value === status);
  return item?.color ?? 'default';
}

/** 按状态返回中文名 */
export function activityStatusToName(
  status: Activity_Status | string | undefined,
): string {
  const item = activityStatusList.find((s) => s.value === status);
  return item?.label ?? '未知';
}

/** 优惠券有效期类型选项 */
export const couponValidityTypeList = [
  { label: '固定截止日期', value: 'FIXED_DATE' },
  { label: '领取后 N 天', value: 'RELATIVE_DAYS' },
] as const;

// ==============================
// 活动 CRUD（ACT-01/06/10）
// ==============================

/** 活动列表 — 组件内 hook */
export function useListActivities(
  query: PaginationQuery,
  options?: UseQueryOptions<actservicev1_ListActivityResponse, Error>,
) {
  return useQuery({
    queryKey: ['listActivities', query],
    queryFn: () => apiClient.activityService.List(query.toRawParams()),
    ...options,
  });
}

/** 活动列表 — 命令式（VxeGrid proxyConfig 用） */
export async function fetchListActivities(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listActivities', params],
    queryFn: () => apiClient.activityService.List(params.toRawParams()),
    retry: 0,
    // 列表须实时反映增删改/发布结果：禁用新鲜期缓存，
    // 否则全局 staleTime(60s) 内 gridApi.reload() 会命中旧缓存（与 fetchListStores 同因）
    staleTime: 0,
  });
}

/** 活动详情 — 组件内 hook */
export function useGetActivity(
  req: actservicev1_GetActivityRequest,
  options?: UseQueryOptions<actservicev1_Activity, Error>,
) {
  return useQuery({
    queryKey: ['getActivity', req],
    queryFn: () => apiClient.activityService.Get(req),
    ...options,
  });
}

/** 活动详情 — 命令式 */
export async function fetchActivity(
  params: actservicev1_GetActivityRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getActivity', params],
    queryFn: () => apiClient.activityService.Get(params),
    retry: 0,
    // 乐观锁场景必须拿最新数据，禁用 Vue Query 的新鲜期缓存（与 fetchStore 同因）
    staleTime: 0,
  });
}

/** 新建活动（草稿，服务端生成 activityCode） */
export function useCreateActivity(
  options?: UseMutationOptions<
    actservicev1_Activity,
    Error,
    { data: actservicev1_Activity }
  >,
) {
  return useMutation({
    mutationFn: ({ data }) =>
      apiClient.activityService.Create({ data } as actservicev1_CreateActivityRequest),
    ...options,
  });
}

/** 编辑活动（updateMask + version 乐观锁；已发布后场次/问卷/组合 disabled 由视图守卫） */
export function useUpdateActivity(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values }: { id: number; values: Record<string, any> }) =>
      apiClient.activityService.Update({
        id,
        data: values as actservicev1_Activity,
        // updateMask 由提交字段名拼接（驼峰）：version 是乐观锁令牌（顶层字段）不得进 mask，
        // id 由路径绑定不得进 mask（弃用 makeUpdateMask——它会强制附加 id 被后端白名单拒绝）
        updateMask: Object.keys(values ?? {})
          .filter((k) => k !== 'version')
          .join(','),
        version: values.version ?? 0,
      } as actservicev1_UpdateActivityRequest),
    ...options,
  });
}

/** 删除活动（仅草稿态） */
export function useDeleteActivity(
  options?: UseMutationOptions<
    object,
    Error,
    actservicev1_DeleteActivityRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_DeleteActivityRequest) =>
      apiClient.activityService.Delete(req),
    ...options,
  });
}

// ==============================
// 发布 / 关闭（ACT-06 / ACT-10）
// ==============================

/** 发布活动（5 项校验 + 深拷贝快照 + QR + 条件更新） */
export function usePublishActivity(
  options?: UseMutationOptions<
    actservicev1_PublishActivityResponse,
    Error,
    actservicev1_PublishActivityRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_PublishActivityRequest) =>
      apiClient.activityService.Publish(req),
    ...options,
  });
}

/** 关闭活动（条件更新 status->CLOSED） */
export function useCloseActivity(
  options?: UseMutationOptions<
    object,
    Error,
    actservicev1_CloseActivityRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_CloseActivityRequest) =>
      apiClient.activityService.Close(req),
    ...options,
  });
}

// ==============================
// 协办门店（ACT-05）
// ==============================

/** 协办门店列表（含门店简要 name/code/status） */
export function useListActivityStores(
  req: actservicev1_ListActivityStoresRequest,
  options?: UseQueryOptions<actservicev1_ListActivityStoresResponse, Error>,
) {
  return useQuery({
    queryKey: ['listActivityStores', req],
    queryFn: () => apiClient.activityService.ListActivityStores(req),
    ...options,
  });
}

/** 协办门店列表 — 命令式（抽屉内 loadStores 用，须在 setup 外调用） */
export async function fetchListActivityStores(
  req: actservicev1_ListActivityStoresRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['listActivityStores', req],
    queryFn: () => apiClient.activityService.ListActivityStores(req),
    retry: 0,
    // 增删后须即时反映：禁用新鲜期缓存（与 fetchListStores 同因）
    staleTime: 0,
  });
}

/** 新增协办门店（原子批量，草稿/已发布均可增） */
export function useAddActivityStores(
  options?: UseMutationOptions<
    object,
    Error,
    actservicev1_AddActivityStoresRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_AddActivityStoresRequest) =>
      apiClient.activityService.AddActivityStores(req),
    ...options,
  });
}

/** 移除协办门店（仅草稿态） */
export function useRemoveActivityStore(
  options?: UseMutationOptions<
    object,
    Error,
    actservicev1_RemoveActivityStoreRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_RemoveActivityStoreRequest) =>
      apiClient.activityService.RemoveActivityStore(req),
    ...options,
  });
}

// ==============================
// 活动二维码（ACT-06 / D-05）
// ==============================

/** 查看活动二维码（验证码明文 + 成品图地址 + 刷新人） */
export function useGetActivityQrCode(
  req: actservicev1_GetActivityQrCodeRequest,
  options?: UseQueryOptions<actservicev1_ActivityQrCode, Error>,
) {
  return useQuery({
    queryKey: ['getActivityQrCode', req],
    queryFn: () => apiClient.activityService.GetQrCode(req),
    ...options,
  });
}

/** 活动二维码 — 命令式（弹窗内 loadQrCode 用，须在 setup 外调用） */
export async function fetchActivityQrCode(req: actservicev1_GetActivityQrCodeRequest) {
  return queryClient.fetchQuery({
    queryKey: ['getActivityQrCode', req],
    queryFn: () => apiClient.activityService.GetQrCode(req),
    retry: 0,
    // 验证码可能刚被刷新接口更新，禁用新鲜期缓存（与 fetchStoreQrCode 同因）
    staleTime: 0,
  });
}

/** 刷新活动验证码（旧码失效 + 重绘成品图） */
export function useRefreshActivityQrCode(
  options?: UseMutationOptions<
    actservicev1_ActivityQrCode,
    Error,
    actservicev1_RefreshActivityQrCodeRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_RefreshActivityQrCodeRequest) =>
      apiClient.activityService.RefreshQrCode(req),
    ...options,
  });
}

// ==============================
// 活动快照（ViewSnapshot）
// ==============================

/** 查看活动快照（发布固化的问卷/组合深拷贝内容） */
export function useViewActivitySnapshot(
  req: actservicev1_ViewActivitySnapshotRequest,
  options?: UseQueryOptions<actservicev1_ActivitySnapshot, Error>,
) {
  return useQuery({
    queryKey: ['viewActivitySnapshot', req],
    queryFn: () => apiClient.activityService.ViewSnapshot(req),
    ...options,
  });
}

// ==============================
// 优惠券（M2，ACT-09）
// ==============================

/** 优惠券列表 */
export function useListActivityCoupons(
  req: actservicev1_ListActivityCouponsRequest,
  options?: UseQueryOptions<actservicev1_ListActivityCouponsResponse, Error>,
) {
  return useQuery({
    queryKey: ['listActivityCoupons', req],
    queryFn: () => apiClient.activityService.ListCoupons(req),
    ...options,
  });
}

/** 优惠券列表 — 命令式（抽屉内 loadCoupons 用，须在 setup 外调用） */
export async function fetchListActivityCoupons(
  req: actservicev1_ListActivityCouponsRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['listActivityCoupons', req],
    queryFn: () => apiClient.activityService.ListCoupons(req),
    retry: 0,
    // 增删后须即时反映：禁用新鲜期缓存（与 fetchListStores 同因）
    staleTime: 0,
  });
}

/** 新建优惠券（券名同活动内唯一 ACT-R51） */
export function useCreateActivityCoupon(
  options?: UseMutationOptions<
    object,
    Error,
    actservicev1_CreateActivityCouponRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_CreateActivityCouponRequest) =>
      apiClient.activityService.CreateCoupon(req),
    ...options,
  });
}

/** 编辑优惠券（updateMask + version 乐观锁） */
export function useUpdateActivityCoupon(
  options?: UseMutationOptions<
    object,
    Error,
    { activityId: number; couponId: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({
      activityId,
      couponId,
      values,
    }: {
      activityId: number;
      couponId: number;
      values: Record<string, any>;
    }) =>
      apiClient.activityService.UpdateCoupon({
        id: activityId,
        couponId,
        data: values as actservicev1_ActivityCoupon,
        // version 是乐观锁令牌（顶层字段），不得进 updateMask，否则后端字段白名单可能拒绝
        updateMask: makeUpdateMask(
          Object.keys(values ?? {}).filter((k) => k !== 'version'),
        ),
        version: values.version ?? 0,
      } as actservicev1_UpdateActivityCouponRequest),
    ...options,
  });
}

/** 删除优惠券（逻辑删除，不回收已发放 ACT-R54） */
export function useDeleteActivityCoupon(
  options?: UseMutationOptions<
    object,
    Error,
    actservicev1_DeleteActivityCouponRequest
  >,
) {
  return useMutation({
    mutationFn: (req: actservicev1_DeleteActivityCouponRequest) =>
      apiClient.activityService.DeleteCoupon(req),
    ...options,
  });
}
