// 飞书登录、绑定和解绑接口。错误原样抛出，由页面按原因码说明。
import { hcmApiClient } from '#/api/client';
import { RequestClient } from '#/transport/rest';

export const feishuLogin = hcmApiClient.feishuLogin; // 登录前后本人使用
export const feishuLinks = hcmApiClient.enterpriseFeishu; // 管理员使用

/** 读取飞书登录是否开启。开启时返回应用编号，没有开启时返回空。 */
export async function readFeishuApp(): Promise<string | undefined> {
  const { appId, enabled } = await feishuLogin.ReadFeishuStatus({});
  return enabled && appId ? appId : undefined;
}

/**
 * 用指定令牌单独请求。
 * 不走公共请求：旧令牌返回 401 时，不能触发续期，也不能把刚登录的人退出。
 */
async function requestWith<T>(token: string, path: string, method: string) {
  const client = new RequestClient({
    baseURL: import.meta.env.VITE_GLOB_API_URL,
  });
  // 令牌只放在请求头里。
  const reply = await client.request<unknown>(`admin/v1/${path}`, {
    data: method === 'POST' ? '{}' : undefined,
    headers: { Authorization: `Bearer ${token}` },
    method,
  });
  return (reply as { data: T }).data;
}

/** 在服务器上退出指定的登录。 */
export async function revokeSession(token: string) {
  await requestWith<object>(token, 'logout', 'POST');
}

/** 查出令牌属于哪个账号。只用来比较是不是同一个人。 */
export async function sessionOwner(token: string): Promise<number | undefined> {
  const user = await requestWith<{ id?: number }>(token, 'me', 'GET');
  return user.id;
}
