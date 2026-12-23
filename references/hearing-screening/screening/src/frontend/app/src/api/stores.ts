// src/frontend/app/src/api/stores.ts
// MINI-HOME 模块：门店 3 端点封装
// 契约 docs/modules/mini-home-api-and-sequence.md §3 + i_store.proto
// 路径相对 BASE_URL（已含 /api/v1）；成功响应裸 JSON
import request from '@/utils/request'
import type { GetStoreResponse, ListStoresResponse } from '@/types/stores'

// MHOME-13 门店列表（契约 §3.3）
export function fetchStores(params?: {
  latitude?: number
  longitude?: number
  limit?: number
}) {
  let url = '/stores'
  const query: string[] = []
  if (params?.latitude !== undefined && params?.longitude !== undefined) {
    query.push(`latitude=${params.latitude}`)
    query.push(`longitude=${params.longitude}`)
  }
  if (params?.limit !== undefined) {
    query.push(`limit=${params.limit}`)
  }
  if (query.length > 0) {
    url += `?${query.join('&')}`
  }
  return request<ListStoresResponse>({
    url,
    method: 'GET',
  })
}

// MHOME-10 门店详情（契约 §3.4）
export function fetchStore(storeId: number) {
  return request<GetStoreResponse>({
    url: `/stores/${storeId}`,
    method: 'GET',
  })
}

// 记录到店（用户扫门店码后调用）
export interface RecordStoreVisitResponse {
  success: boolean
  message: string
}

export function recordStoreVisit(storeId: number) {
  return request<RecordStoreVisitResponse>({
    url: '/stores/visit',
    method: 'POST',
    data: { storeId },
  })
}
