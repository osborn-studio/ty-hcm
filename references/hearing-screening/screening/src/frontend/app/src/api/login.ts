import request from '@/utils/request'

// 微信小程序一键登录（code + phone_code）
export function wechatLogin(code: string, phoneCode: string) {
  return request({
    url: '/auth/wechat/login',
    method: 'POST',
    data: { code, phone_code: phoneCode },
  })
}

// 微信小程序手动输入手机号登录（getPhoneNumber 未开通时使用）
export function wechatLoginWithManualPhone(code: string, phone: string) {
  return request({
    url: '/auth/wechat/login/manual',
    method: 'POST',
    data: { code, phone },
  })
}

export function refreshToken(accessToken: string, refreshToken: string) {
  return request({
    url: '/auth/wechat/refresh',
    method: 'POST',
    data: { accessToken, refreshToken },
  })
}

export function logout() {
  return request({ url: '/auth/logout', method: 'POST' })
}
