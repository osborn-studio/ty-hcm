// 影响数量、时刻和名称的统一写法。只管显示，不参与任何办理判断。
import { $t } from '@vben/locales';
import { preferences } from '@vben/preferences';

import { formatScopeTime } from '../../app/permission/role/scope-time';

// 没有账套时区的页面按本机时区显示，并写出时区名。
const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

/** 十进制非负整数保持字符串形态，避免大整数精度损失。 */
export function validCount(value?: string): value is string {
  return typeof value === 'string' && /^\d+$/.test(value);
}

/** 数量不完整时写没有读到，不显示成 0。 */
export function countText(value?: string): string {
  return validCount(value) ? value : $t('osAccess.hcm.unread');
}

/** 把时刻写成年月日时分秒加时区名。没有时刻返回空，认不出的保留原文。 */
export function momentText(value?: string, zone = localZone): string {
  if (!value) return '';
  const context = { bookId: '0', evaluatedAt: undefined, timeZone: zone };
  return formatScopeTime(value, context, preferences.app.locale) || value;
}

/** 连接几个名称，没有名称的也占一位，不会悄悄少一项。 */
export function joinNames(names: readonly (string | undefined)[]): string {
  const mark = preferences.app.locale === 'en-US' ? ', ' : '、';
  return names.map((name) => name || $t('osAccess.hcm.unread')).join(mark);
}
