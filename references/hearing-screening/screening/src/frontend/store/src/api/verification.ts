/**
 * 核销相关 API
 * 调用 VER 模块接口（/admin/v1/verifications）
 */
import request from './request'

// 核销请求参数
export interface VerifyRequest {
	verifyCode: string // 8位核销码
}

// 核销响应
export interface VerifyResponse {
	subjectRecordId: number
	subjectNo: string
	appointedStoreId: number
	appointedStoreName: string
	actualVerifyStoreId: number
	actualVerifyStoreName: string
	operatedAt: string
	verifyCodeStatus: string
	alreadyVerified?: boolean
}

// 门店核销（正常核销）
export function verify(data: VerifyRequest) {
	return request<VerifyResponse>({
		url: '/admin/v1/verifications:verify',
		method: 'POST',
		data,
	})
}

// 待核销名单
export function listPending(params?: { page?: number; pageSize?: number }) {
	return request({
		url: '/admin/v1/verifications:pending',
		method: 'GET',
		data: params,
	})
}

// 核销记录列表
export function listRecords(params?: { page?: number; pageSize?: number; activityId?: number; storeId?: number }) {
	return request({
		url: '/admin/v1/verifications',
		method: 'GET',
		data: params,
	})
}

// 按核销码查询受试记录（用于核销确认页）
export function getSubjectByVerifyCode(verifyCode: string) {
	return request({
		url: `/admin/v1/verifications/subjects/by-verify-code/${verifyCode}`,
		method: 'GET',
	})
}

// 获取全量检测结果（复用医生端接口）
export function getAllResults(subjectId: number) {
	return request({
		url: `/admin/v1/doctor/subjects/${subjectId}/all-results`,
		method: 'GET',
	})
}
