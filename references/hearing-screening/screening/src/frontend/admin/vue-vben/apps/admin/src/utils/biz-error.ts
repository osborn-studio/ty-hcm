/**
 * 业务错误文案提取（跨模块公共，自 TST utils 提升）
 *
 * transport 的 request() 对失败请求抛出的是"扁平化的 HttpResponse"
 * (request-client.ts 中 `throw error.response.data`)，即 { code, reason, message, metadata }，
 * 故 message 位于 error 顶层(error.message)；同时兼容未被解包的 axios error
 * (error.response.data.message，如认证流程)。
 */

// 提取后端可读错误文案(守卫 409/校验 400 的中文 message 直出)，回退 fallback。
export function bizErrMsg(error: any, fallback: string): string {
  const msg = error?.response?.data?.message || error?.message;
  // message 存在且非空白则直出，否则回退
  return typeof msg === 'string' && msg.trim() ? msg : fallback;
}
