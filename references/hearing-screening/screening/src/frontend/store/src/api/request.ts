/**
 * HTTP 请求封装
 * 功能：Bearer token 自动注入 / 401 自动刷新 / 强制登出
 * 参考物业端 request.ts
 */

interface RequestOptions {
	url: string
	method?: 'GET' | 'POST' | 'PUT' | 'DELETE'
	data?: any
	header?: Record<string, string>
	skipAuth?: boolean
	timeout?: number
	_isRetry?: boolean
}

interface ApiResponse<T = any> {
	code: number
	msg: string
	data: T
}

// 管理端 API 基础路径（通过 vite proxy 代理到 localhost:8000）
const BASE_URL: string = import.meta.env.VITE_API_BASE_URL || ''
const DEFAULT_TIMEOUT = 15000

let isRefreshing = false
let refreshSubscribers: Array<(token: string) => void> = []

function onTokenRefreshed(newToken: string) {
	refreshSubscribers.forEach(cb => cb(newToken))
	refreshSubscribers = []
}

function addRefreshSubscriber(cb: (token: string) => void) {
	refreshSubscribers.push(cb)
}

function applyRequestInterceptors(options: RequestOptions): RequestOptions {
	const token = uni.getStorageSync('token') || ''
	if (import.meta.env.DEV) {
		console.log('[Request]', options.method || 'GET', options.url, '| Token:', token ? `Bearer ${token.substring(0, 20)}...` : 'missing')
	}
	if (!options.skipAuth && token) {
		options.header = {
			...options.header,
			Authorization: `Bearer ${token}`,
		}
	}
	return options
}

async function tryRefreshToken(): Promise<string | null> {
	const storedRefreshToken = uni.getStorageSync('refreshToken') || ''
	if (!storedRefreshToken) return null

	try {
		const res = await new Promise<any>((resolve, reject) => {
			uni.request({
				url: `${BASE_URL}/admin/v1/refresh-token`,
				method: 'POST',
				data: { grantType: 'refresh_token', refreshToken: storedRefreshToken },
				header: { 'Content-Type': 'application/json' },
				timeout: 10000,
				success: (r: any) => resolve(r),
				fail: (err: any) => reject(err),
			})
		})
		if (res.statusCode === 200 && res.data?.accessToken) {
			uni.setStorageSync('token', res.data.accessToken)
			uni.setStorageSync('refreshToken', res.data.refreshToken || '')
			return res.data.accessToken
		}
		return null
	} catch {
		return null
	}
}

function handleResponse<T>(res: any, resolve: (value: ApiResponse<T>) => void, reject: (reason: any) => void) {
	const statusCode = res.statusCode
	const data = res.data

	if (statusCode === 401 || (data && data.code === 401)) {
		reject(data || { code: 401, msg: '登录已过期' })
		return
	}
	if (statusCode >= 500) {
		uni.showToast({ title: '服务器繁忙，请稍后重试', icon: 'none', duration: 2000 })
		reject(data || { code: statusCode, msg: '服务器错误' })
		return
	}
	if (statusCode >= 400) {
		const errorMsg = (data && (data.message || data.msg)) || '请求失败'
		uni.showToast({ title: errorMsg, icon: 'none', duration: 2000 })
		reject(data || { code: statusCode, message: '请求失败' })
		return
	}
	// 成功响应处理
	if (statusCode >= 200 && statusCode < 300) {
		// Kratos 直接返回数据（没有 code 字段），包装成统一格式
		if (data && typeof data.code !== 'undefined') {
			if (data.code === 200 || data.code === 0) {
				resolve(data)
			} else {
				uni.showToast({ title: data.message || data.msg || '请求失败', icon: 'none', duration: 2000 })
				reject(data)
			}
			return
		}
		// 包装为统一格式
		resolve({ code: 200, msg: 'success', data: data } as ApiResponse<T>)
		return
	}
	// 其他状态码
	if (data) {
		resolve({ code: 200, msg: 'success', data: data } as ApiResponse<T>)
	} else {
		resolve({ code: statusCode, msg: 'success', data: null } as ApiResponse<T>)
	}
}

function forceLogout() {
	uni.clearStorageSync()
	uni.reLaunch({ url: '/pages/login/login' })
}

const request = <T = any>(options: RequestOptions): Promise<ApiResponse<T>> => {
	options = applyRequestInterceptors(options)
	const { method = 'GET', data, header: customHeader, _isRetry } = options
	const header: Record<string, string> = {
		'Content-Type': 'application/json',
		...customHeader,
	}

	return new Promise((resolve, reject) => {
		uni.request({
			url: `${BASE_URL}${options.url}`,
			method,
			data,
			header,
			timeout: options.timeout || DEFAULT_TIMEOUT,
			success(res: any) {
				const statusCode = res.statusCode
				const is401 = statusCode === 401 || (res.data && res.data.code === 401)

				if (is401 && !_isRetry) {
					if (isRefreshing) {
						addRefreshSubscriber((newToken: string) => {
							options._isRetry = true
							options.header = { ...options.header, Authorization: `Bearer ${newToken}` }
							request<T>(options).then(resolve).catch(reject)
						})
						return
					}
					isRefreshing = true
					tryRefreshToken().then(newToken => {
						isRefreshing = false
						if (newToken) {
							onTokenRefreshed(newToken)
							options._isRetry = true
							options.header = { ...options.header, Authorization: `Bearer ${newToken}` }
							request<T>(options).then(resolve).catch(reject)
						} else {
							refreshSubscribers = []
							uni.showToast({
								title: '登录已过期，请重新登录',
								icon: 'none',
								duration: 2000,
								complete() {
									setTimeout(forceLogout, 2000)
								},
							})
							reject(res.data || { code: 401, msg: '登录已过期' })
						}
					}).catch(() => {
						isRefreshing = false
						refreshSubscribers = []
						forceLogout()
						reject({ code: 401, msg: '登录已过期' })
					})
					return
				}

				if (is401 && _isRetry) {
					forceLogout()
					reject(res.data || { code: 401, msg: '登录已过期' })
					return
				}

				handleResponse<T>(res, resolve, reject)
			},
			fail(err: any) {
				uni.showToast({ title: '网络异常，请检查网络连接', icon: 'none', duration: 2000 })
				reject(err)
			},
		})
	})
}

export default request
