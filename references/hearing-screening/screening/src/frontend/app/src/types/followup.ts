// src/frontend/app/src/types/followup.ts
// MINI-HOME R2 模块：回访预约类型定义
// 契约 src/backend/api/protos/mobile/service/v1/i_follow_up.proto

// ========== 核销码 ==========

/**
 * 核销码状态枚举
 * NONE: 未预约
 * ACTIVE: 有效
 * INACTIVE: 失效（已取消）
 * VERIFIED: 已核销
 */
export type VerifyCodeStatus = 'NONE' | 'ACTIVE' | 'INACTIVE' | 'VERIFIED'

/**
 * 核销码响应
 */
export interface MyVerifyCode {
  /** 核销码明文（ACTIVE/INACTIVE + 已到店 返回） */
  verifyCode?: string
  /** 核销码二维码图片 URL */
  verifyQrImageUrl?: string
  /** 核销码状态 */
  verifyCodeStatus: VerifyCodeStatus
  /** 生成时间 */
  generatedAt?: string
  /** 是否已扫门店码到店（true 时才展示核销码明文/二维码） */
  hasArrivedAtStore?: boolean
}

// ========== 预约信息 ==========

/**
 * 预约信息响应
 */
export interface MyAppointment {
  /** 是否已预约 */
  hasAppointment: boolean
  /** 预约门店名称 */
  storeName?: string
  /** 预约门店地址 */
  storeAddress?: string
  /** 预约门店电话 */
  storePhone?: string
  /** 客服二维码 URL */
  customerServiceQrUrl?: string
}

// ========== 优惠券 ==========

/**
 * 优惠券状态枚举
 * ISSUED: 已发放
 * USED: 已使用
 * EXPIRED: 已过期
 */
export type CouponStatus = 'ISSUED' | 'USED' | 'EXPIRED'

/**
 * 优惠券信息
 */
export interface MyCoupon {
  /** 优惠券名称 */
  couponName: string
  /** 权益描述 */
  benefitDesc: string
  /** 生效时间 */
  validFrom: string
  /** 失效时间 */
  validUntil: string
  /** 优惠券状态 */
  status: CouponStatus
  /** 券发放记录 ID（CV-05，canvas-id 唯一性 + 定位券） */
  couponIssueId?: number
  /** 券核销码（仅 ISSUED 下发，CV-R27；USED/EXPIRED 无此字段） */
  couponCode?: string
  /** 券二维码图片 URL（仅 ISSUED 下发，CV-R27；USED/EXPIRED 无此字段） */
  couponQrImageUrl?: string
}

/**
 * 优惠券列表响应
 */
export interface MyCouponsResponse {
  items: MyCoupon[]
}
