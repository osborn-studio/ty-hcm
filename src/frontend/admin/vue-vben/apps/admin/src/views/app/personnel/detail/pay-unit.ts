// 图 24、25、36、43 的工资金额共用公司给出的币种和计薪周期。
import { $t } from '@vben/locales';

// 沿用详情已有文案，兼容已给出中文周期的历史单据。
const periods = new Map([
  ['DAILY', 'day'],
  ['DAY', 'day'], // 按天
  ['HOUR', 'hour'], // 按小时
  ['HOURLY', 'hour'],
  ['MONTH', 'month'], // 按月
  ['MONTHLY', 'month'],
  ['PIECE', 'piece'], // 按件
]);

// 已知周期取中文或英文名称，缺失值不推测，未知枚举不回显。
export function payUnit(currency?: string, unit = '') {
  const period = periods.get(unit);
  const prior = ['件', '天', '小时', '月'].includes(unit) ? unit : undefined;
  const cycle = period ? $t(`personnelDetail.${period}`) : prior;
  const money = currency === 'CNY' ? $t('personnelDetail.yuan') : currency;
  return [money, cycle].filter(Boolean).join('/');
}
