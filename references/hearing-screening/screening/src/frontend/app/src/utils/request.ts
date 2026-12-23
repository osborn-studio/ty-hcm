// src/utils/request.ts
interface RequestOptions {
  url: string
  method?: 'GET' | 'POST' | 'PUT' | 'DELETE'
  data?: any
  header?: Record<string, string>
  /** 跳过请求拦截器（不自动注入token） */
  skipAuth?: boolean
  /** 自定义超时（毫秒） */
  timeout?: number
  /** 内部标记：正在重试，不再触发 refresh */
  _isRetry?: boolean
}

// 响应契约（c_mini §7.3）：
// - 成功 = 裸 proto JSON（无 code/message），handleResponse 末尾 fallthrough 直接 resolve 原始 data；
// - 错误 = Kratos 信封 { code, reason, message, metadata }，handleResponse 读 data.message 做 toast。

// API 基础路径：优先 Vite 环境变量（.env.development/.env.production 注入），缺省按构建环境兜底
// （mp-weixin 运行时无 vite proxy，必须绝对地址；dev/build 模式经 .env.* 分别注入，c_mini §8 R-BASEURL）
// 注意：不抽成独立 @/config 模块——mp-weixin 对新增顶层模块的运行时 require 注册不稳定
// （报 "module config/index.js is not defined"），故直接在此内联读 env 变量。
const BASE_URL: string =
  import.meta.env.VITE_API_BASE_URL ||
  (import.meta.env.DEV
    ? '/api/v1'
    : 'https://example.invalid/mobile/v1')

// 默认超时 15 秒
const DEFAULT_TIMEOUT = 15000

// Refresh lock: prevent concurrent refresh attempts
let isRefreshing = false
let refreshSubscribers: Array<(token: string) => void> = []

function onTokenRefreshed(newToken: string) {
  refreshSubscribers.forEach(cb => cb(newToken))
  refreshSubscribers = []
}

function addRefreshSubscriber(cb: (token: string) => void) {
  refreshSubscribers.push(cb)
}

// ============ 请求拦截器 ============
function applyRequestInterceptors(options: RequestOptions): RequestOptions {
  const token = uni.getStorageSync('token') || ''

  // 统一注入 token（标准 Authorization: Bearer xxx 格式）
  if (!options.skipAuth && token) {
    options.header = {
      ...options.header,
      Authorization: `Bearer ${token}`,
    }
  }

  return options
}

// ============ Token Refresh ============
async function tryRefreshToken(): Promise<string | null> {
  const storedRefreshToken = uni.getStorageSync('refreshToken') || ''
  const storedAccessToken = uni.getStorageSync('token') || ''

  if (!storedRefreshToken || !storedAccessToken) {
    return null
  }

  try {
    const res = await new Promise<any>((resolve, reject) => {
      uni.request({
        url: `${BASE_URL}/auth/wechat/refresh`,
        method: 'POST',
        data: { accessToken: storedAccessToken, refreshToken: storedRefreshToken },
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

// ============ 响应拦截器 ============
function handleResponse<T>(res: any, resolve: (value: T) => void, reject: (reason: any) => void) {
  const statusCode = res.statusCode
  const data = res.data

  // HTTP 层面 401
  if (statusCode === 401 || (data && data.code === 401)) {
    reject(data || { code: 401, message: '登录已过期' })
    return
  }

  // HTTP 5xx
  if (statusCode >= 500) {
    uni.showToast({ title: '服务器繁忙，请稍后重试', icon: 'none', duration: 2000 })
    reject(data || { code: statusCode, message: '服务器错误' })
    return
  }

  // HTTP 4xx
  if (statusCode >= 400) {
    // HTTP 4xx：读 Kratos 错误信封的 message 字段
    uni.showToast({ title: (data && data.message) || '请求失败', icon: 'none', duration: 2000 })
    reject(data || { code: statusCode, message: '请求失败' })
    return
  }

  // 业务层面成功
  if (data && data.code === 200) {
    resolve(data)
    return
  }

  // 业务层面其他错误码
  if (data && data.code) {
    if (data.code === 401) {
      reject(data)
    } else {
      // 业务错误码：读 Kratos 错误信封的 message 字段
      uni.showToast({ title: data.message || '请求失败', icon: 'none', duration: 2000 })
    }
    reject(data)
    return
  }

  // 无业务 code 的正常响应（直接返回原始数据）
  resolve(data)
}

function forceLogout() {
  uni.clearStorageSync()
  uni.reLaunch({ url: '/pages/login/login' })
}

// 返回 Promise<T>：成功响应是裸 JSON（无信封），handleResponse fallthrough 直接 resolve 原始 data 为 T
const request = <T = any>(options: RequestOptions): Promise<T> => {
  // 请求拦截器
  options = applyRequestInterceptors(options)

  const { method = 'GET', data, header: customHeader, _isRetry } = options

  const header: Record<string, string> = {
    'Content-Type': 'application/json',
    ...customHeader,
  }

  const requestData = data

  return new Promise<T>((resolve, reject) => {
    uni.request({
      url: `${BASE_URL}${options.url}`,
      method,
      data: requestData,
      header,
      timeout: options.timeout || DEFAULT_TIMEOUT,
      success(res: any) {
        const statusCode = res.statusCode
        const is401 = statusCode === 401 || (res.data && res.data.code === 401)

        // Auto-refresh on 401 (only on first attempt, not on retry)
        if (is401 && !_isRetry) {
          if (isRefreshing) {
            // Queue this request to retry after refresh completes
            addRefreshSubscriber((newToken: string) => {
              if (!newToken) {
                reject(res.data || { code: 401, message: '登录已过期' })
                return
              }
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
              // Retry original request
              options._isRetry = true
              options.header = { ...options.header, Authorization: `Bearer ${newToken}` }
              request<T>(options).then(resolve).catch(reject)
            } else {
              // 通知所有排队的请求（避免 promise 永远挂起导致内存泄漏）
              refreshSubscribers.forEach(cb => cb(''))
              refreshSubscribers = []
              uni.showToast({
                title: '登录已过期，请重新登录',
                icon: 'none',
                duration: 2000,
                complete() {
                  setTimeout(forceLogout, 2000)
                },
              })
              reject(res.data || { code: 401, message: '登录已过期' })
            }
          }).catch(() => {
            isRefreshing = false
            // 通知所有排队的请求（避免 promise 永远挂起导致内存泄漏）
            refreshSubscribers.forEach(cb => cb(''))
            refreshSubscribers = []
            forceLogout()
            reject({ code: 401, message: '登录已过期' })
          })
          return
        }

        if (is401 && _isRetry) {
          // Refresh also failed, force logout
          forceLogout()
          reject(res.data || { code: 401, message: '登录已过期' })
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
