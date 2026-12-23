import type {
  verservicev1_Verification as Verification,
  verservicev1_ForceVerifyVerificationRequest,
  verservicev1_ListCandidateStoresResponse,
  verservicev1_ListPendingVerificationResponse,
  verservicev1_ListVerificationResponse,
  verservicev1_VerifyVerificationRequest,
  verservicev1_VerifyVerificationResponse,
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

// 核销码状态枚举复用 FOL（共享概念，硬编码标签，对齐 followup.ts 风格）
import { verifyCodeStatusList } from './followup';

// ==================== 待核销名单（VER-01）====================

// 组件内 hook
export function useListPendingVerifications(
  query: PaginationQuery,
  options?: UseQueryOptions<
    verservicev1_ListPendingVerificationResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['listPendingVerifications', query],
    queryFn: () =>
      apiClient.verificationService.ListPending(query.toRawParams()),
    ...options,
  });
}

// Store / 外部调用
export async function fetchListPendingVerifications(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listPendingVerifications', params],
    queryFn: () =>
      apiClient.verificationService.ListPending(params.toRawParams()),
    retry: 0,
  });
}

// ==================== 门店核销（VER-02）====================

// 正常核销（响应含 alreadyVerified：false=本次成功 / true=已被他人核销幂等）
export function useVerify(
  options?: UseMutationOptions<
    verservicev1_VerifyVerificationResponse,
    Error,
    verservicev1_VerifyVerificationRequest
  >,
) {
  return useMutation({
    mutationFn: (req: verservicev1_VerifyVerificationRequest) =>
      apiClient.verificationService.Verify(req),
    ...options,
  });
}

// 强制核销（仅主办方，跑错店场景）
export function useForceVerify(
  options?: UseMutationOptions<
    verservicev1_VerifyVerificationResponse,
    Error,
    verservicev1_ForceVerifyVerificationRequest
  >,
) {
  return useMutation({
    mutationFn: (req: verservicev1_ForceVerifyVerificationRequest) =>
      apiClient.verificationService.ForceVerify(req),
    ...options,
  });
}

// ==================== 核销记录列表（VER-R30，append-only）====================

export function useListVerifications(
  query: PaginationQuery,
  options?: UseQueryOptions<verservicev1_ListVerificationResponse, Error>,
) {
  return useQuery({
    queryKey: ['listVerifications', query],
    queryFn: () =>
      apiClient.verificationService.ListRecords(query.toRawParams()),
    ...options,
  });
}

export async function fetchListVerifications(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listVerifications', params],
    queryFn: () =>
      apiClient.verificationService.ListRecords(params.toRawParams()),
    retry: 0,
  });
}

// ==================== 协办门店候选（主办方核销选门店；VER 专用，与 FOL useListCandidateStores 区分）====================

export function useListVerificationCandidateStores(
  activityId: number,
  options?: UseQueryOptions<verservicev1_ListCandidateStoresResponse, Error>,
) {
  return useQuery({
    queryKey: ['listVerificationCandidateStores', activityId],
    queryFn: () =>
      apiClient.verificationService.GetCandidateStores({ activityId }),
    ...options,
  });
}

// ==================== 枚举工具 ====================
// 注：核销码状态 verifyCodeStatusList/verifyCodeStatusToColor 由 FOL followup.ts 统一导出（共享概念），
// 经 #/api 复用，此处不重复定义。下方仅保留 FOL 未提供的 verifyCodeStatusToName + VER 专属 forceVerifyToColor。

// 核销码状态名（复用 FOL verifyCodeStatusList 的硬编码标签，对齐 followup.ts 风格）
export function verifyCodeStatusToName(status?: string) {
  return verifyCodeStatusList.find((s) => s.value === status)?.label ?? '';
}

// 预约时间段枚举（MORNING/AFTERNOON/EVENING）
export const appointmentSlotList = [
  { label: '上午', value: 'MORNING' },
  { label: '下午', value: 'AFTERNOON' },
  { label: '晚上', value: 'EVENING' },
] as const;

// 预约时间段名称
export function appointmentSlotToName(slot?: string) {
  return appointmentSlotList.find((s) => s.value === slot)?.label ?? slot ?? '';
}

// 强制核销标记（布尔 → Tag 色）
export const forceVerifyToColor = (v?: boolean) => (v ? '#ED6A0C' : '#86909C');

export type {
  Verification,
  verservicev1_VerifyVerificationResponse as VerifyResponse,
};
