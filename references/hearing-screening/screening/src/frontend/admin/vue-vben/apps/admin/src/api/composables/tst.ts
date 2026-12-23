import type {
  hearingtestservicev1_ComboFromTemplateResponse,
  hearingtestservicev1_GetTestComboRequest,
  hearingtestservicev1_GetTestComboUsageRequest,
  hearingtestservicev1_GetTestItemRequest,
  hearingtestservicev1_GetTestTypeRequest,
  hearingtestservicev1_ListTestComboResponse,
  hearingtestservicev1_ListTestItemResponse,
  hearingtestservicev1_ListTestTypeResponse,
  hearingtestservicev1_PreviewMappingRequest,
  hearingtestservicev1_PreviewMappingResponse,
  hearingtestservicev1_ReplaceComboItemInput,
  hearingtestservicev1_TestCombo,
  hearingtestservicev1_TestComboDetailResponse,
  hearingtestservicev1_TestComboUsageResponse,
  hearingtestservicev1_TestItem,
  hearingtestservicev1_TestItemDetailResponse,
  hearingtestservicev1_TestType,
  hearingtestservicev1_TestTypeDetailResponse,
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
// 测试类型管理 (TestType) — TST-01
// ==============================

// 分页查询测试类型（列表项含聚合列 itemCount）
export function useListTestTypes(
  query: PaginationQuery,
  options?: UseQueryOptions<hearingtestservicev1_ListTestTypeResponse, Error>,
) {
  return useQuery({
    queryKey: ['listTestTypes', query],
    queryFn: () => apiClient.tstTestTypeService.List(query.toRawParams()),
    ...options,
  });
}

// 命令式拉取类型列表（ApiSelect 远程/条目归属选择用）
export async function fetchListTestTypes(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listTestTypes', params],
    queryFn: () => apiClient.tstTestTypeService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

// 查询类型详情（含 itemCount）
export function useGetTestType(
  req: hearingtestservicev1_GetTestTypeRequest,
  options?: UseQueryOptions<hearingtestservicev1_TestTypeDetailResponse, Error>,
) {
  return useQuery({
    queryKey: ['getTestType', req],
    queryFn: () => apiClient.tstTestTypeService.Get(req),
    ...options,
  });
}

// 命令式拉取类型详情（drawer 回查用）
export async function fetchTestType(
  params: hearingtestservicev1_GetTestTypeRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getTestType', params],
    queryFn: () => apiClient.tstTestTypeService.Get(params),
    staleTime: 0,
    retry: 0,
  });
}

// 创建类型：view 层传裸 values，内部包 { data }
export function useCreateTestType(
  options?: UseMutationOptions<object, Error, Record<string, any>>,
) {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      apiClient.tstTestTypeService.Create({
        data: { ...values } as hearingtestservicev1_TestType,
      }),
    ...options,
  });
}

// 更新类型：只传变化字段，内部自动生成 camelCase updateMask
export function useUpdateTestType(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values }: { id: number; values: Record<string, any> }) =>
      apiClient.tstTestTypeService.Update({
        id,
        data: { ...values } as hearingtestservicev1_TestType,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 批量删除类型：view 层传 { ids }（后端整批原子，预置/被引用整批 409）
export function useDeleteTestTypes(
  options?: UseMutationOptions<object, Error, { ids: number[] }>,
) {
  return useMutation({
    mutationFn: ({ ids }: { ids: number[] }) =>
      apiClient.tstTestTypeService.Delete({ ids }),
    ...options,
  });
}

// ==============================
// 测试条目管理 (TestItem) — TST-02/03
// ==============================

// 分页查询测试条目（含聚合列 refComboCount；过滤字段见接口契约 §3）
export function useListTestItems(
  query: PaginationQuery,
  options?: UseQueryOptions<hearingtestservicev1_ListTestItemResponse, Error>,
) {
  return useQuery({
    queryKey: ['listTestItems', query],
    queryFn: () => apiClient.tstTestItemService.List(query.toRawParams()),
    ...options,
  });
}

// 命令式拉取条目列表（组合编排器候选区/预览条目选择用）
export async function fetchListTestItems(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listTestItems', params],
    queryFn: () => apiClient.tstTestItemService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

// 查询条目详情（含 xmlMapping 全文与 refComboCount）
export function useGetTestItem(
  req: hearingtestservicev1_GetTestItemRequest,
  options?: UseQueryOptions<hearingtestservicev1_TestItemDetailResponse, Error>,
) {
  return useQuery({
    queryKey: ['getTestItem', req],
    queryFn: () => apiClient.tstTestItemService.Get(req),
    ...options,
  });
}

// 命令式拉取条目详情（映射配置回查用）
export async function fetchTestItem(
  params: hearingtestservicev1_GetTestItemRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getTestItem', params],
    queryFn: () => apiClient.tstTestItemService.Get(params),
    staleTime: 0,
    retry: 0,
  });
}

// 创建条目：view 层传裸 values（data_type 分支字段由表单组装）
export function useCreateTestItem(
  options?: UseMutationOptions<object, Error, Record<string, any>>,
) {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      apiClient.tstTestItemService.Create({
        data: { ...values } as hearingtestservicev1_TestItem,
      }),
    ...options,
  });
}

// 更新条目：只传变化字段（引用态守卫由后端按 mask 判定）
export function useUpdateTestItem(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values }: { id: number; values: Record<string, any> }) =>
      apiClient.tstTestItemService.Update({
        id,
        data: { ...values } as hearingtestservicev1_TestItem,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 批量删除条目：view 层传 { ids }（被组合引用/预置整批 409）
export function useDeleteTestItems(
  options?: UseMutationOptions<object, Error, { ids: number[] }>,
) {
  return useMutation({
    mutationFn: ({ ids }: { ids: number[] }) =>
      apiClient.tstTestItemService.Delete({ ids }),
    ...options,
  });
}

// 映射预览（TST-03）：按钮触发的取数动作，用 mutation（携带 sample+itemIds，防刷 10 次/分钟）
export function usePreviewMapping(
  options?: UseMutationOptions<
    hearingtestservicev1_PreviewMappingResponse,
    Error,
    hearingtestservicev1_PreviewMappingRequest
  >,
) {
  return useMutation({
    mutationFn: (req: hearingtestservicev1_PreviewMappingRequest) =>
      apiClient.tstTestItemService.PreviewMapping(req),
    ...options,
  });
}

// ==============================
// 测试组合管理 (TestCombo) — TST-05~11
// ==============================

// 分页查询组合列表（过滤 is_template/status/name/is_enabled）
export function useListTestCombos(
  query: PaginationQuery,
  options?: UseQueryOptions<hearingtestservicev1_ListTestComboResponse, Error>,
) {
  return useQuery({
    queryKey: ['listTestCombos', query],
    queryFn: () => apiClient.tstTestComboService.List(query.toRawParams()),
    ...options,
  });
}

// 命令式拉取组合列表（模板选择/复制源选择用）
export async function fetchListTestCombos(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listTestCombos', params],
    queryFn: () => apiClient.tstTestComboService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

// 查询组合详情（返回 { data, items }，items 按 sortOrder 升序含条目全量与类型名）
export function useGetTestCombo(
  req: hearingtestservicev1_GetTestComboRequest,
  options?: UseQueryOptions<
    hearingtestservicev1_TestComboDetailResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['getTestCombo', req],
    queryFn: () => apiClient.tstTestComboService.Get(req),
    ...options,
  });
}

// 命令式拉取组合详情（编排器进入回填用）
export async function fetchTestCombo(
  params: hearingtestservicev1_GetTestComboRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getTestCombo', params],
    queryFn: () => apiClient.tstTestComboService.Get(params),
    staleTime: 0,
    retry: 0,
  });
}

// 创建组合：view 层传裸 values（生命周期字段服务端强制初值）
export function useCreateTestCombo(
  options?: UseMutationOptions<object, Error, Record<string, any>>,
) {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      apiClient.tstTestComboService.Create({
        data: { ...values } as hearingtestservicev1_TestCombo,
      }),
    ...options,
  });
}

// 更新组合元信息：变化字段进 updateMask；乐观锁 lockVersion 仅进 data(供后端比对,不入 mask,
// 否则触发生命周期字段守卫 409)。
export function useUpdateTestCombo(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; lockVersion: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({
      id,
      values,
      lockVersion,
    }: {
      id: number;
      lockVersion: number;
      values: Record<string, any>;
    }) =>
      apiClient.tstTestComboService.Update({
        id,
        // lockVersion 进 data 供乐观锁比对,但不进 updateMask
        data: { ...values, lockVersion } as hearingtestservicev1_TestCombo,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 批量删除组合：view 层传 { ids }（LOCKED/预置/被引用整批 409）
export function useDeleteTestCombos(
  options?: UseMutationOptions<object, Error, { ids: number[] }>,
) {
  return useMutation({
    mutationFn: ({ ids }: { ids: number[] }) =>
      apiClient.tstTestComboService.Delete({ ids }),
    ...options,
  });
}

// 条目全量替换（TST-05/09）：lockVersion 在请求顶层，成功后 structVersion+1、lockVersion+1
export function useReplaceComboItems(
  options?: UseMutationOptions<
    object,
    Error,
    {
      comboId: number;
      items: hearingtestservicev1_ReplaceComboItemInput[];
      lockVersion: number;
    }
  >,
) {
  return useMutation({
    mutationFn: ({
      comboId,
      items,
      lockVersion,
    }: {
      comboId: number;
      items: hearingtestservicev1_ReplaceComboItemInput[];
      lockVersion: number;
    }) =>
      apiClient.tstTestComboService.ReplaceItems({
        comboId,
        items,
        lockVersion,
      }),
    ...options,
  });
}

// 发布组合（DRAFT→PUBLISHED，前置校验+幂等）
export function usePublishCombo(
  options?: UseMutationOptions<object, Error, { id: number }>,
) {
  return useMutation({
    mutationFn: ({ id }: { id: number }) =>
      apiClient.tstTestComboService.Publish({ id }),
    ...options,
  });
}

// 撤回发布（PUBLISHED→DRAFT，前置 isUsed==false，幂等）
export function useUnpublishCombo(
  options?: UseMutationOptions<object, Error, { id: number }>,
) {
  return useMutation({
    mutationFn: ({ id }: { id: number }) =>
      apiClient.tstTestComboService.Unpublish({ id }),
    ...options,
  });
}

// 转存为模板（TST-06，name 可省，默认"{源名}-模板"）
export function useSaveComboAsTemplate(
  options?: UseMutationOptions<
    object,
    Error,
    { name?: string; sourceId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ sourceId, name }: { name?: string; sourceId: number }) =>
      apiClient.tstTestComboService.SaveAsTemplate({
        sourceId,
        name: name ?? '',
      }),
    ...options,
  });
}

// 从模板创建组合（TST-07，响应含 disabledItemIds 警告）
export function useCreateComboFromTemplate(
  options?: UseMutationOptions<
    hearingtestservicev1_ComboFromTemplateResponse,
    Error,
    { name: string; templateId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ templateId, name }: { name: string; templateId: number }) =>
      apiClient.tstTestComboService.FromTemplate({ templateId, name }),
    ...options,
  });
}

// 复制组合（TST-08，含 LOCKED/预置源，得可编辑 DRAFT 副本）
export function useCopyCombo(
  options?: UseMutationOptions<
    object,
    Error,
    { name?: string; sourceId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ sourceId, name }: { name?: string; sourceId: number }) =>
      apiClient.tstTestComboService.Copy({ sourceId, name: name ?? '' }),
    ...options,
  });
}

// 使用情况（TST-11，act_dat_enabled=false 时返回 degraded 空列表）
export function useGetComboUsage(
  req: hearingtestservicev1_GetTestComboUsageRequest,
  options?: UseQueryOptions<hearingtestservicev1_TestComboUsageResponse, Error>,
) {
  return useQuery({
    queryKey: ['getComboUsage', req],
    queryFn: () => apiClient.tstTestComboService.GetUsage(req),
    ...options,
  });
}

// 锁定钩子（仅平台运维校正，生产路径为 DAT 进程内调用；页面一般不用，保留）
export function useMarkComboUsed(
  options?: UseMutationOptions<object, Error, { comboId: number }>,
) {
  return useMutation({
    mutationFn: ({ comboId }: { comboId: number }) =>
      apiClient.tstTestComboService.MarkUsed({ comboId }),
    ...options,
  });
}

// ==============================
// 枚举工具（dataType / side / entryMode / comboStatus / sourceType）
// 键统一 enum.tst.* 命名空间（i18n 由任务 0003 补齐）
// ==============================

// 数据类型枚举
const DATA_TYPES = ['NUMBER', 'ENUM', 'TEXT'] as const;

export const dataTypeList = computed(() =>
  DATA_TYPES.map((v) => ({ value: v, label: t(`enum.tst.dataType.${v}`) })),
);

export function dataTypeToName(dataType?: string) {
  return dataType ? t(`enum.tst.dataType.${dataType}`) : '';
}

// 侧别枚举
const SIDES = ['LEFT', 'RIGHT', 'NONE'] as const;

export const sideList = computed(() =>
  SIDES.map((v) => ({ value: v, label: t(`enum.tst.side.${v}`) })),
);

export function sideToName(side?: string) {
  return side ? t(`enum.tst.side.${side}`) : '';
}

// 录入方式枚举
const ENTRY_MODES = ['MANUAL', 'DEVICE', 'COMPUTED'] as const;

export const entryModeList = computed(() =>
  ENTRY_MODES.map((v) => ({ value: v, label: t(`enum.tst.entryMode.${v}`) })),
);

export function entryModeToName(entryMode?: string) {
  return entryMode ? t(`enum.tst.entryMode.${entryMode}`) : '';
}

// 组合生命周期状态枚举
const COMBO_STATUS = ['DRAFT', 'PUBLISHED', 'LOCKED'] as const;

export const comboStatusList = computed(() =>
  COMBO_STATUS.map((v) => ({
    value: v,
    label: t(`enum.tst.comboStatus.${v}`),
  })),
);

export function comboStatusToName(status?: string) {
  return status ? t(`enum.tst.comboStatus.${status}`) : '';
}

// 状态色：草稿灰 / 已发布绿 / 已锁定橙
export function comboStatusToColor(status?: string) {
  switch (status) {
    case 'DRAFT': {
      return '#86909C';
    }
    case 'LOCKED': {
      return '#FA8C16';
    }
    case 'PUBLISHED': {
      return '#52C41A';
    }
    default: {
      return '#C9CDD4';
    }
  }
}

// 溯源类型枚举
const SOURCE_TYPES = ['NEW', 'TEMPLATE', 'COPY'] as const;

export const comboSourceTypeList = computed(() =>
  SOURCE_TYPES.map((v) => ({ value: v, label: t(`enum.tst.sourceType.${v}`) })),
);

export function comboSourceTypeToName(sourceType?: string) {
  return sourceType ? t(`enum.tst.sourceType.${sourceType}`) : '';
}
