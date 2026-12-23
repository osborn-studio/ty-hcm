import type {
  storeservicev1_CreateStoreStaffRequest,
  storeservicev1_DeleteStoreStaffRequest,
  storeservicev1_ListStoreStaffResponse,
  storeservicev1_StoreStaff as StoreStaff,
  storeservicev1_UpdateStoreStaffRequest,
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

// ==================== 员工列表 ====================

export function useListStoreStaff(
  query: PaginationQuery,
  options?: UseQueryOptions<storeservicev1_ListStoreStaffResponse, Error>,
) {
  return useQuery({
    queryKey: ['listStoreStaff', query],
    queryFn: () => apiClient.storeStaffService.List(query.toRawParams()),
    ...options,
  });
}

export async function fetchListStoreStaff(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listStoreStaff', params],
    queryFn: () => apiClient.storeStaffService.List(params.toRawParams()),
    retry: 0,
  });
}

// ==================== 员工详情 ====================

export async function fetchStoreStaff(id: number) {
  return apiClient.storeStaffService.Get({ id });
}

// ==================== 创建 / 更新 / 删除 ====================

export function useCreateStoreStaff(
  options?: UseMutationOptions<
    object,
    Error,
    storeservicev1_CreateStoreStaffRequest
  >,
) {
  return useMutation({
    mutationFn: (req: storeservicev1_CreateStoreStaffRequest) =>
      apiClient.storeStaffService.Create(req),
    ...options,
  });
}

export function useUpdateStoreStaff(
  options?: UseMutationOptions<
    object,
    Error,
    storeservicev1_UpdateStoreStaffRequest
  >,
) {
  return useMutation({
    mutationFn: (req: storeservicev1_UpdateStoreStaffRequest) =>
      apiClient.storeStaffService.Update(req),
    ...options,
  });
}

export function useDeleteStoreStaff(
  options?: UseMutationOptions<
    object,
    Error,
    storeservicev1_DeleteStoreStaffRequest
  >,
) {
  return useMutation({
    mutationFn: (req: storeservicev1_DeleteStoreStaffRequest) =>
      apiClient.storeStaffService.Delete(req),
    ...options,
  });
}

// ==================== 枚举工具（员工状态）====================

export const storeStaffStatusList = [
  { label: '在职', value: 'ACTIVE', color: 'green' },
  { label: '停用', value: 'INACTIVE', color: 'red' },
] as const;

export function storeStaffStatusToColor(status?: string) {
  return (
    storeStaffStatusList.find((s) => s.value === status)?.color ?? 'default'
  );
}

export function storeStaffStatusToName(status?: string) {
  return storeStaffStatusList.find((s) => s.value === status)?.label ?? '';
}

export type { StoreStaff };
