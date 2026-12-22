// 选账结果必须统一替换当前会话。无效回执不得写入一半的新凭据。
import type { TokenReply } from '#/api/generated/hcm/hcm/service/v1';

interface SessionState {
  accessToken: string; // 访问凭据
  refreshToken: string; // 续期凭据
  accessTokenExpireTime: number; // 下一次访问到期
  refreshTokenExpireTime: number; // 续期到期
}
interface Transition {
  clear: () => void; // 旧订阅、缓存、权限与草稿失效
  install: (state: SessionState) => void; // 一次替换有效会话
  reload: () => void; // 整页重入，重建动态菜单
}

// 生成客户端的过期时间按秒传递，存储使用毫秒绝对时间。
function expiry(value: string | undefined, now: number) {
  const seconds = Number(value);
  const result = now + seconds * 1000;
  if (!Number.isSafeInteger(result) || seconds <= 0)
    throw new Error('Invalid session lifetime');
  return result;
}

// 首先核实完整回执，然后再修改当前会话。
export function bookTransition(
  reply: TokenReply,
  effects: Transition,
  now = Date.now(),
) {
  if (!reply.access_token || !reply.refresh_token)
    throw new Error('Incomplete session');
  const session = {
    accessToken: reply.access_token,
    refreshToken: reply.refresh_token,
    accessTokenExpireTime: expiry(reply.expires_in, now),
    refreshTokenExpireTime: expiry(reply.refresh_expires_in, now),
  };
  // 核实全部字段后再清除旧状态。
  effects.clear();
  effects.install(session);
  effects.reload();
}
