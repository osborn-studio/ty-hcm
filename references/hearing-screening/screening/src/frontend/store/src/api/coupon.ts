/**
 * 优惠券核销相关 API（CV 模块，/admin/v1/coupon-verifications）
 * 走 admin-server :7788（信封，业务在 metadata；request.ts fallthrough 兼容裸 JSON）
 */
import request from './request'

// 券核销请求参数
export interface VerifyCouponRequest {
	couponCode: string // 8 位券核销码
}

// 券反查预览响应（CV-R16，不下发内部 id）
export interface CouponPreview {
	couponName: string
	benefitDesc: string
	subjectNo: string
	status: 'ISSUED' | 'USED' | 'EXPIRED'
	validUntil: string
}

// 券核销响应（CV-R17）
export interface UseCouponByCodeResponse {
	couponName: string
	subjectNo: string
	status: string // 核销后 USED
	usedAt: string // 幂等命中返历史 usedAt
	alreadyUsed: boolean
}

// 按券码反查预览（券核销确认页，只读）
export function getCouponByCode(couponCode: string) {
	return request<CouponPreview>({
		url: `/admin/v1/coupon-verifications/by-code/${couponCode}`,
		method: 'GET',
	})
}

// 券核销（POST，单券 ISSUED→USED）
export function verifyCoupon(data: VerifyCouponRequest) {
	return request<UseCouponByCodeResponse>({
		url: '/admin/v1/coupon-verifications:verify',
		method: 'POST',
		data,
	})
}
