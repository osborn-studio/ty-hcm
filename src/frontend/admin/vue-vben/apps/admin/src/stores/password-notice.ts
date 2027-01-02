// 把改密码和重置的失败换成说明加下一步。只按原因码判断，不显示服务器原文。
import { $t } from '@vben/locales';

import { waiting } from './feishu/notice';

// 服务器返回的原因码，以接口文档为准。
const reasons = new Set([
  'ACCOUNT_FORBIDDEN',
  'ACCOUNT_NOT_FOUND',
  'LOGIN_TOO_FREQUENT',
  'PASSWORD_INVALID',
  'PASSWORD_RESET_ADMIN',
  'PASSWORD_RESET_DEPARTED',
  'PASSWORD_RESET_DISABLED',
  'PASSWORD_RESET_INVALID',
  'PASSWORD_RESET_SELF',
  'PASSWORD_SAME',
  'PASSWORD_WEAK',
  'PASSWORD_WRONG',
]);

/** 正在做什么，用来说明结果不明时怎么办。 */
export type PasswordAction = 'change' | 'issue' | 'use';

// 给人看的提示。
export interface PasswordNotice {
  next: string; // 下一步怎么办
  reason: string; // 原因码，供页面判断和写日志
  title: string; // 发生了什么
}

// 服务器错误里会用到的部分。
interface Refusal {
  code?: number | string;
  reason?: string;
  retryAfter?: string; // 受限时要等的秒数
}

/** 换成页面提示。没有到达服务器或服务器出错时，不能说没有办成。 */
export function passwordNotice(
  cause: unknown,
  action: PasswordAction,
): PasswordNotice {
  const error = cause as Refusal | undefined;
  const status = Number(error?.code);
  if (!status || status >= 500) {
    return {
      next: $t(`password.unsure.${action}`),
      reason: 'UNSURE',
      title: $t('password.unsure.title'),
    };
  }
  const known = reasons.has(error?.reason ?? '');
  const reason = known ? String(error?.reason) : 'UNKNOWN';
  const time = reason === 'LOGIN_TOO_FREQUENT' ? waiting(error) : undefined;
  return {
    // 能说清等多久的就写明。
    next: time
      ? $t('feishu.waitNext', { time })
      : $t(`password.reason.${reason}.next`),
    reason,
    title: $t(`password.reason.${reason}.title`),
  };
}
