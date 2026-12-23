/**
 * 认证相关 API
 * 登录 / 修改密码
 */
import request from './request'

// 门店端登录（用户名+密码）- 使用独立账号体系
export function storeLogin(data: { username: string; password: string }) {
	return request({
		url: '/admin/v1/store-staff/login',
		method: 'POST',
		data: {
			username: data.username,
			password: data.password,
		},
	})
}

// 修改密码
export function changePassword(data: { oldPassword: string; newPassword: string }) {
	return request({
		url: '/admin/v1/store-staff/change-password',
		method: 'POST',
		data,
	})
}
