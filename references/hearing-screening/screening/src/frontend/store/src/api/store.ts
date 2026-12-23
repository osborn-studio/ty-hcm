/**
 * 门店相关 API
 * 门店信息 / 到店记录
 */
import request from './request'

// 门店信息
export interface StoreInfo {
	id: number
	name: string
	code: string
	address: string
	phone: string
	latitude: number
	longitude: number
}

// 获取门店详情
export function fetchStore(storeId: number) {
	return request<{ store: StoreInfo }>({
		url: `/admin/v1/stores/${storeId}`,
		method: 'GET',
	})
}

// 记录到店（扫门店二维码时调用）
export function recordStoreVisit(storeId: number) {
	return request({
		url: '/api/v1/stores/visit',
		method: 'POST',
		data: { storeId },
	})
}
