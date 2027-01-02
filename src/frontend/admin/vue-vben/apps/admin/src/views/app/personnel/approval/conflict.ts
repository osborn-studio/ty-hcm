// 审批拒绝只取已约定的业务原因，保留重新核对入口，不回显原始异常。
import { $t } from '@vben/locales';

import { t } from './labels';

// 缺额日是逐日清单，不推算首尾区间，拒绝夹带其他字段。
function capacityMessage(message: unknown) {
  const days =
    typeof message === 'string' &&
    /^入职编制不足：(\d{4}-\d{2}-\d{2}(?:、\d{4}-\d{2}-\d{2})*)$/u.exec(
      message,
    )?.[1];
  return days
    ? $t('personnelDesk.capacityDays', { days })
    : t('capacityChanged');
}

// 未获授权、失效或不明错误沿用原路径。
export function approvalConflict(error: unknown, kind?: string) {
  if (!error || typeof error !== 'object' || Reflect.get(error, 'code') !== 409)
    return;
  // 名单逐人受理，不可宣称整批都没有保存。
  if (kind === 'OPENING') return t('openingChanged');
  switch (Reflect.get(error, 'reason')) {
    case 'PER_ENTRY_CAPACITY': {
      return capacityMessage(Reflect.get(error, 'message'));
    }
    case 'PER_ENTRY_OWNER_LAPSED': {
      return t('ownerLapsed');
    }
    case 'PER_EXIT_RECHECK': {
      return t('exitRecheck');
    }
    case 'PER_NAME_RECHECK': {
      return t('nameRecheck');
    }
  }
}
