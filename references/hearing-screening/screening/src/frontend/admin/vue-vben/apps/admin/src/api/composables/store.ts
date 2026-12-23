import type {
  storeservicev1_Store_Status as Store_Status,
  storeservicev1_CreateStoreResponse,
  storeservicev1_ListStoreResponse,
  storeservicev1_Store,
  storeservicev1_StoreQrCode,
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
import { type PaginationQuery } from '#/transport/rest';

const t = i18n.global.t;

// 门店类型再导出（业务层经 #/api 统一入口引用，禁止直连 generated）
export type { storeservicev1_Store, storeservicev1_StoreQrCode };

// ==============================
// 门店列表查询
// ==============================

// 列表查询 — 组件内 hook
export function useListStores(
  query: PaginationQuery,
  options?: UseQueryOptions<storeservicev1_ListStoreResponse, Error>,
) {
  return useQuery({
    queryKey: ['listStores', query],
    queryFn: () => apiClient.storeService.List(query.toRawParams()),
    ...options,
  });
}

// 列表查询 — Store / Grid proxy 外部调用
export async function fetchListStores(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listStores', params],
    queryFn: () => apiClient.storeService.List(params.toRawParams()),
    retry: 0,
    // 列表须实时反映增删改/启停结果：禁用新鲜期缓存，
    // 否则全局 staleTime(60s) 内 gridApi.reload() 会命中旧缓存导致状态列不更新
    staleTime: 0,
  });
}

// ==============================
// 门店详情
// ==============================

// 详情查询 — 编辑/启停前取最新 version 必用（乐观锁协议，接口文档 §2.4）
export async function fetchStore(id: number) {
  return queryClient.fetchQuery({
    queryKey: ['getStore', { id }],
    queryFn: () => apiClient.storeService.Get({ id }),
    retry: 0,
    // 乐观锁场景必须拿最新数据，禁用 Vue Query 的新鲜期缓存
    staleTime: 0,
  });
}

// ==============================
// 门店创建 / 更新 / 删除
// ==============================

// 创建门店（响应含 id 与最终编码）
export function useCreateStore(
  options?: UseMutationOptions<
    storeservicev1_CreateStoreResponse,
    Error,
    { data: storeservicev1_Store }
  >,
) {
  return useMutation({
    mutationFn: ({ data }) => apiClient.storeService.Create({ data }),
    ...options,
  });
}

// 更新门店（编辑/启停共用）
// 注意：禁用脚手架 makeUpdateMask——它会附加 id，后端门店 mask 白名单会拒绝；
// version 为顶层字段（乐观锁），取自详情接口
export function useUpdateStore(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any>; version: number }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values, version }) =>
      apiClient.storeService.Update({
        id,
        data: { ...values } as storeservicev1_Store,
        updateMask: Object.keys(values ?? {}).join(','),
        version,
      }),
    ...options,
  });
}

// 删除门店（逻辑删除，服务端做引用前置校验）
export function useDeleteStore(
  options?: UseMutationOptions<object, Error, number>,
) {
  return useMutation({
    mutationFn: (id) => apiClient.storeService.Delete({ id }),
    ...options,
  });
}

// ==============================
// 门店二维码
// ==============================

// 查看门店二维码（仅 store:qrcode:view 权限链路返回验证码类字段）
export async function fetchStoreQrCode(id: number) {
  return queryClient.fetchQuery({
    queryKey: ['getStoreQrCode', { id }],
    queryFn: () => apiClient.storeService.GetQrCode({ id }),
    retry: 0,
    // 验证码可能刚被他人刷新，禁用新鲜期缓存
    staleTime: 0,
  });
}

// 刷新门店验证码（旧码立即失效，响应携带新码与新图地址）
export async function refreshStoreQrCode(id: number) {
  return apiClient.storeService.RefreshQrCode({ id });
}

// ==============================
// 枚举与工具函数
// ==============================

// 门店状态选项（搜索下拉与表单单选共用）
export const storeStatusList = computed(() => [
  { value: 'ENABLED', label: t('enum.store.status.ENABLED') },
  { value: 'DISABLED', label: t('enum.store.status.DISABLED') },
]);

// 门店状态 → Tag 颜色映射
const STORE_STATUS_COLOR_MAP: Record<string, string> = {
  ENABLED: '#52C41A',
  DISABLED: '#909399',
  DEFAULT: '#86909C',
};

// 门店状态转颜色
export function storeStatusToColor(status?: Store_Status) {
  return (
    STORE_STATUS_COLOR_MAP[status as string] ??
    STORE_STATUS_COLOR_MAP.DEFAULT ??
    '#86909C'
  );
}

// 门店状态转显示名
export function storeStatusToName(status?: Store_Status) {
  const map: Record<string, string> = {
    ENABLED: t('enum.store.status.ENABLED'),
    DISABLED: t('enum.store.status.DISABLED'),
  };
  return map[status as string] ?? '';
}

// 识别乐观锁版本冲突错误（服务端文案固定，接口文档 §1.2）
export function isStoreVersionConflict(error: unknown): boolean {
  const message = (error as { message?: string })?.message ?? '';
  return message.includes('数据已被他人修改');
}
