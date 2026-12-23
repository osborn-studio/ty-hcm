// src/frontend/app/src/api/followup.ts
// MINI-HOME R2 模块：回访预约 API 封装
// 契约 src/backend/api/protos/mobile/service/v1/i_follow_up.proto
import request from '@/utils/request'
import type { MyVerifyCode, MyAppointment, MyCouponsResponse } from '@/types/followup'

// ========== 核销码 ==========

/**
 * 获取我的核销码
 * GET /api/v1/followup/qrcode
 */
export function fetchMyVerifyCode() {
  return request<MyVerifyCode>({
    url: '/followup/qrcode',
    method: 'GET',
  })
}

// ========== 预约信息 ==========

/**
 * 获取我的预约信息
 * GET /api/v1/followup/appointment
 */
export function fetchMyAppointment() {
  return request<MyAppointment>({
    url: '/followup/appointment',
    method: 'GET',
  })
}

// ========== 优惠券 ==========

/**
 * 获取我的优惠券列表
 * GET /api/v1/followup/coupons
 */
export function fetchMyCoupons() {
  return request<MyCouponsResponse>({
    url: '/followup/coupons',
    method: 'GET',
  })
}

/**
 * 重新生成券二维码
 * POST /api/v1/followup/coupons/{couponIssueId}/regenerate-qr
 */
export function regenerateCouponQrCode(couponIssueId: number) {
  return request<{ success: boolean; message: string }>({
    url: `/followup/coupons/${couponIssueId}/regenerate-qr`,
    method: 'POST',
  })
}
