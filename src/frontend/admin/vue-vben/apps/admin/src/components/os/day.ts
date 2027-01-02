// 页面上的日期写法。档案和历史用完整日期，直接显示原值，不经过这里。
import { $t, i18n } from '@vben/locales';

/** 一天的毫秒数。 */
const DAY = 86_400_000;

/** 日期和今天相差几天，不是日期时返回 undefined。 */
function distance(value: string, today: string) {
  const days = (Date.parse(value) - Date.parse(today)) / DAY;
  return Number.isNaN(days) ? undefined : Math.round(days);
}

/**
 * 今天前后一天写昨天、今天、明天，今年写月和日，跨年写完整日期。
 * today 用后端给的业务日，不用电脑自己的日期。
 */
export function dayText(value: string, today: string) {
  const days = distance(value, today);
  if (days === undefined) return value;
  if (days === 0) return $t('os.day.today');
  if (days === -1) return $t('os.day.yesterday');
  if (days === 1) return $t('os.day.tomorrow');
  if (value.slice(0, 4) !== today.slice(0, 4)) return value;
  // 今年的日期按语言写月和日。
  if (i18n.global.locale.value === 'zh-CN')
    return `${Number(value.slice(5, 7))} 月 ${Number(value.slice(8, 10))} 日`;
  return new Intl.DateTimeFormat('en-GB', {
    day: 'numeric',
    month: 'short',
    timeZone: 'UTC',
  }).format(new Date(value));
}
