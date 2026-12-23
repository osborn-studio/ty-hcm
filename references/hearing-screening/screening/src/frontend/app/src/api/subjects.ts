// src/frontend/app/src/api/subjects.ts
// MINI-HOME 模块：受试记录与报告 2 端点封装
// 契约 docs/modules/mini-home-api-and-sequence.md §3
// 路径相对 BASE_URL（已含 /api/v1）；成功响应裸 JSON
import request from '@/utils/request'
import type { GetReportResponse, ListMyRecordsResponse } from '@/types/subjects'

// MHOME-06 筛查记录列表（契约 §3.1）
export function fetchMyRecords(limit: number = 20) {
  return request<ListMyRecordsResponse>({
    url: `/subjects/my-records?limit=${limit}`,
    method: 'GET',
  })
}

// MHOME-08 报告详情（契约 §3.2）
export function fetchReport(subjectId: number) {
  return request<GetReportResponse>({
    url: `/subjects/${subjectId}/report`,
    method: 'GET',
  })
}
