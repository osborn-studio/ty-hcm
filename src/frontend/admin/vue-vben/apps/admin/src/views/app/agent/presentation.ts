// 短码允许页、「AI 工具」页和用户管理共用的显示文字。
import type { hcmservicev1_AgentTokenItem as TokenItem } from '#/api/generated/hcm/admin/service/v1';

import { $t } from '@vben/locales';
import { formatDate } from '@vben/utils';

import { scopes } from './choice';

const LONGEST = 64; // 电脑名字最多显示这么多字

/** 电脑名字是对方自报的。去掉控制字符和改变方向的字符，只当普通文字。 */
export function deviceText(raw: string | undefined) {
  const text = (raw ?? '').replaceAll(/\p{C}/gu, '').trim();
  return [...text].slice(0, LONGEST).join('') || $t('agent.device.noName');
}

/** 来源也是自报的，只认两种，其他的不照抄。 */
export function channelText(channel: string | undefined) {
  const known = channel === 'cli' || channel === 'mcp';
  return $t(`agent.device.${known ? channel : 'other'}`);
}

/** 一项的名称，取冒号前面的部分作词条名。 */
export function scopeText(scope: string) {
  return $t(`agent.scope.${scope.split(':')[0]}`);
}

/** 能读哪几项，按固定顺序。 */
export function scopesText(list: string[] | undefined) {
  return scopes
    .filter((scope) => list?.includes(scope))
    .map((scope) => scopeText(scope))
    .join($t('agent.scope.join'));
}

/** 时间按本机时区显示到分钟。 */
export function timeText(time: string | undefined) {
  return String(formatDate(time ?? '', 'YYYY-MM-DD HH:mm'));
}

/** 短码还剩多久。本机时间可能不准，所以不超过本来的有效期，到了也不说死。 */
export function leftText(
  until: string | undefined,
  since: string | undefined,
  now: number,
) {
  const end = Date.parse(until ?? '');
  const whole = end - Date.parse(since ?? '');
  const seconds = Math.ceil(Math.min(end - now, whole) / 1000);
  // 时间写法不对时也按过期处理。
  if (!(seconds > 0)) return $t('agent.device.over');
  if (seconds < 60) return $t('agent.device.seconds', { seconds });
  return $t('agent.device.minutes', {
    minutes: Math.floor(seconds / 60),
    seconds: seconds % 60,
  });
}

// 状态用哪种图形，和其他页面一致。到期和撤销是正常结束，失效要留意。
const kinds: Record<string, 'good' | 'note' | 'warn'> = {
  ACTIVE: 'good',
  EXPIRED: 'note',
  INVALID: 'warn',
  REVOKED: 'note',
};

/** 状态怎么显示。不认识的状态不当作有效。 */
export function statusView(status: string | undefined) {
  const known = status && status in kinds ? status : 'INVALID';
  return {
    active: known === 'ACTIVE',
    hint: known === 'INVALID' ? $t('agent.status.invalidHint') : '',
    kind: kinds[known],
    text: $t(`agent.status.${known}`),
  };
}

/** 全部电脑里最近一次使用的时间。都没用过时为空。 */
export function lastUsed(items: TokenItem[]) {
  const times = items
    .map(({ lastUsedAt }) => Date.parse(lastUsedAt ?? ''))
    .filter((time) => !Number.isNaN(time));
  if (times.length === 0) return '';
  return timeText(new Date(Math.max(...times)).toISOString());
}
