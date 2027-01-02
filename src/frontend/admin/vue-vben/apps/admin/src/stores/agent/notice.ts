// 把 AI 工具登录的失败换成说明加下一步。先认原因码，认不出再看网络状态，不显示服务器原文。
import { $t } from '@vben/locales';

import { waiting } from '../feishu/notice';

// 服务器返回的原因码，以接口约定 3.6 节为准。
const serverReasons = [
  'ACCOUNT_FORBIDDEN',
  'ACCOUNT_NOT_FOUND',
  'AGENT_CODE_INVALID',
  'AGENT_CODE_LIMITED',
  'AGENT_DISABLED',
  'AGENT_ENTRY_ONLY',
  'AGENT_INVALID',
  'AGENT_REASON_REQUIRED',
  'AGENT_REQUEST_CONFLICT',
  'AGENT_SCOPE_CHANGED',
  // 以下同样来自服务器。
  'AGENT_TOKEN_LIMIT',
  'AGENT_TOKEN_NOT_FOUND',
  'PLAT_UNAVAILABLE',
] as const;

// 页面自己判断出来的情况。
const pageReasons = [
  'NETWORK', // 连不上服务器
  'OUTCOME_LOST', // 点过允许，但查不到结果
  'UNKNOWN', // 其他
] as const;

export const reasons: string[] = [...serverReasons, ...pageReasons];
type Reason = (typeof pageReasons)[number] | (typeof serverReasons)[number];

// 给人看的提示。
export interface AgentNotice {
  next: string; // 下一步怎么办
  reason: Reason; // 原因码，供页面判断
  status?: number; // 网络状态，没有到达服务器时为空
  title: string; // 发生了什么
  unsure: boolean; // 不知道服务器有没有办成
}

// 服务器错误里会用到的部分。
interface Refusal {
  code?: number | string;
  reason?: string;
  retryAfter?: string; // 受限时要等的秒数
}

/** 没有原因码时按网络状态判断，网关拒绝时就是这样。 */
function reasonAt(status: number | undefined): Reason {
  if (!status) return 'NETWORK';
  if (status === 429) return 'AGENT_CODE_LIMITED';
  return status > 500 ? 'PLAT_UNAVAILABLE' : 'UNKNOWN';
}

/** 拼出说明。能说清等多久的就写明。 */
function explain(reason: Reason, error?: Refusal, status?: number) {
  const time = reason === 'AGENT_CODE_LIMITED' ? waiting(error) : undefined;
  return {
    next: time
      ? $t('feishu.waitNext', { time })
      : $t(`agent.reason.${reason}.next`),
    reason,
    status,
    title: $t(`agent.reason.${reason}.title`),
  };
}

/** 换成页面提示。 */
export function agentNotice(cause: unknown): AgentNotice {
  // 没有正文，或正文不是 JSON，都当作没有到达服务器。
  const error =
    cause && typeof cause === 'object' ? (cause as Refusal) : undefined;
  const status = typeof error?.code === 'number' ? error.code : undefined;
  const known = reasons.includes(error?.reason ?? '');
  const reason = known ? (error?.reason as Reason) : reasonAt(status);
  // 服务器给了 ACCOUNT 或 AGENT 开头的原因，就是明确拒绝。
  const refused = reason.startsWith('A') || (status ?? 500) < 500;
  return { ...explain(reason, error, status), unsure: !refused };
}

/** 点过允许但没有收到结果，再试时短码又失效了。不能当作没有允许。 */
export function outcomeLost(): AgentNotice {
  return { ...explain('OUTCOME_LOST'), unsure: false };
}
