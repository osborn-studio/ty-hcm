/**
 * Home 首页数据看板 hooks（计划 759562 任务 0003）
 * 契约唯一依据：docs/modules/hom-api-and-sequence.md（阶段 4 唯一接口输入，纪律 5）
 * 覆盖：看板概览（当日/当月/累计 受试·核销·购机 三指标 + 可见范围 scope 三态）
 */
import type {
  homeservicev1_GetDashboardRequest,
  homeservicev1_GetDashboardResponse,
  homeservicev1_GetLocationDistributionRequest,
  homeservicev1_GetLocationDistributionResponse,
} from '#/api/generated/admin/service/v1';

import { useQuery, type UseQueryOptions } from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';

// ==============================
// 看板概览
// ==============================

// 获取首页看板概览（组件内 hook）
// staleTime:0 保证每次挂载取最新计数（全局 60s 缓存会导致刷新后不更新，见 vue-query 坑）
export function useHomeDashboard(
  request: homeservicev1_GetDashboardRequest = { activityCode: '' },
  options?: UseQueryOptions<homeservicev1_GetDashboardResponse, Error>,
) {
  return useQuery({
    queryKey: ['homeDashboard', request],
    queryFn: () => apiClient.homeService.GetDashboard(request),
    staleTime: 0,
    ...options,
  });
}

// 组件外调用（Store/路由守卫）
export async function fetchHomeDashboard(
  request: homeservicev1_GetDashboardRequest = { activityCode: '' },
) {
  return queryClient.fetchQuery({
    queryKey: ['homeDashboard', request],
    queryFn: () => apiClient.homeService.GetDashboard(request),
    retry: 0,
  });
}

// ==============================
// 检测地点分布（HOM-04）
// ==============================

// 获取检测地点分布（按活动地点聚合已检测人次；组件内 hook）
export function useHomeLocationDistribution(
  request: homeservicev1_GetLocationDistributionRequest = { activityCode: '' },
  options?: UseQueryOptions<homeservicev1_GetLocationDistributionResponse, Error>,
) {
  return useQuery({
    queryKey: ['homeLocationDistribution', request],
    queryFn: () => apiClient.homeService.GetLocationDistribution(request),
    staleTime: 0,
    ...options,
  });
}

// 组件外调用
export async function fetchHomeLocationDistribution(
  request: homeservicev1_GetLocationDistributionRequest = { activityCode: '' },
) {
  return queryClient.fetchQuery({
    queryKey: ['homeLocationDistribution', request],
    queryFn: () => apiClient.homeService.GetLocationDistribution(request),
    retry: 0,
  });
}
