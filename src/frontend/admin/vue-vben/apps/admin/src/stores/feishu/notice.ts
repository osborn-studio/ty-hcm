// 把飞书登录、绑定和解绑的失败换成说明加下一步。只按原因码判断，不显示服务器原文。
import { $t } from '@vben/locales';

// 服务器返回的原因码，以接口契约第 3 节为准。
const serverReasons = [
  'ACCOUNT_FORBIDDEN',
  'ACCOUNT_NOT_FOUND',
  'FEISHU_ACCOUNT_BOUND',
  'FEISHU_ACCOUNT_UNAVAILABLE',
  'FEISHU_ALREADY_BOUND',
  'FEISHU_BIND_REFUSED',
  'FEISHU_BUSY',
  'FEISHU_CODE_EXPIRED',
  'FEISHU_DISABLED',
  'FEISHU_INVALID',
  'FEISHU_LINK_CHANGED',
  'FEISHU_NO_ACCESS',
  // 以下同样来自服务器。
  'FEISHU_NOT_BOUND',
  'FEISHU_PASSWORD_WRONG',
  'FEISHU_REASON_REQUIRED',
  'FEISHU_STATE_INVALID',
  'FEISHU_TENANT_MISMATCH',
  'FEISHU_TICKET_INVALID',
  'FEISHU_UNAVAILABLE',
  'FEISHU_USER_SUSPENDED',
  'LOGIN_TOO_FREQUENT',
  'PLAT_UNAVAILABLE',
] as const;

// 页面自己判断出来的情况。
const pageReasons = [
  'ATTEMPTS_USED', // 绑定页次数用完
  'CANCELLED', // 本人在授权页点了拒绝
  'CLIENT_OLD', // 飞书版本太旧
  'CODE_FAILED', // 飞书没有给登录码
  'NETWORK', // 连不上服务器
  'SCRIPT_FAILED', // 飞书脚本没有准备好
  'SIGN_IN_FAILED', // 已确认身份，但登录没有完成
  'UNKNOWN', // 其他
] as const;

export const reasons: string[] = [...serverReasons, ...pageReasons];
type PageReason = (typeof pageReasons)[number];
type Reason = (typeof serverReasons)[number] | PageReason;

// 给本人看的提示。
export interface FeishuNotice {
  attempts?: number; // 绑定页剩余次数
  next: string; // 下一步怎么办
  reason: Reason; // 原因码，供页面判断
  title: string; // 发生了什么
}

// 服务器错误里会用到的部分。
interface Refusal {
  code?: number | string;
  metadata?: { attempts?: string };
  reason?: string;
  retryAfter?: string; // 受限时要等的秒数
}

/** 页面主动停下时抛出，只带原因码，不带登录码等内容。 */
export class FeishuStop extends Error {
  /** 记录停下的原因。 */
  constructor(readonly reason: PageReason | Reason) {
    super(reason);
    this.name = 'FeishuStop';
  }
}

/** 判断属于哪种原因。 */
function reasonOf(error: Refusal | undefined): Reason {
  // 请求没有到达服务器时，没有正文或只有网络错误码。
  if (!error || typeof error !== 'object' || error.code === 'ERR_NETWORK')
    return 'NETWORK';
  if (
    error.reason === 'FEISHU_BIND_REFUSED' &&
    error.metadata?.attempts === '0'
  )
    return 'ATTEMPTS_USED';
  return reasons.includes(error.reason ?? '')
    ? (error.reason as Reason)
    : 'UNKNOWN';
}

/** 等待时间。不足一分钟按秒，其余按分钟向上取整。短码输错太多次时也用它。 */
export function waiting(error: Pick<Refusal, 'retryAfter'> | undefined) {
  const seconds = Number(error?.retryAfter);
  if (!Number.isFinite(seconds) || seconds <= 0) return;
  return seconds < 60
    ? $t('feishu.seconds', { count: Math.ceil(seconds) })
    : $t('feishu.minutes', { count: Math.ceil(seconds / 60) });
}

/** 下一步。能说清等多久、还剩几次的就写明。 */
function nextStep(reason: Reason, error: Refusal | undefined) {
  const time = reason === 'LOGIN_TOO_FREQUENT' ? waiting(error) : undefined;
  if (time) return $t('feishu.waitNext', { time });
  const count = error?.metadata?.attempts;
  if (reason === 'FEISHU_BIND_REFUSED' && count)
    return $t('feishu.attemptsNext', { count });
  return $t(`feishu.reason.${reason}.next`);
}

/** 换成页面提示。 */
export function feishuNotice(cause: unknown): FeishuNotice {
  const error = cause as Refusal | undefined;
  const reason = reasonOf(error);
  const attempts = Number(error?.metadata?.attempts);
  return {
    next: nextStep(reason, error),
    reason,
    title: $t(`feishu.reason.${reason}.title`),
    // 只有绑定页口令不对时才有剩余次数。
    ...(reason === 'FEISHU_BIND_REFUSED' && attempts > 0 ? { attempts } : {}),
  };
}

/** 口令登录受限时的提示。其他错误返回空，沿用原来的处理。 */
export function limitText(cause: unknown) {
  if ((cause as Refusal | undefined)?.reason !== 'LOGIN_TOO_FREQUENT') return;
  const { next, title } = feishuNotice(cause);
  return $t('feishu.join', { next, title });
}
