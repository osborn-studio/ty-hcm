// 卡住的单据文案，保留计数原文。
import { $t } from '@vben/locales';

// 业务列、办理动作和结果提示使用独立词条。
export function blockedText(
  key: string,
  values: Record<string, number | string> = {},
) {
  return $t(`personnelBlocked.${key}`, values);
}
