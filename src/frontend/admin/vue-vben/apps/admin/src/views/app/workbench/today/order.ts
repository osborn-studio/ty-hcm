// 先做哪件：逾期的、今天到期的、挡住别人的、最早到期的。整页只挑一件放蓝块。
import type { TodayItem } from './rows';
import type { Task } from './rules';

/** 几天之内算快到期。 */
const SOON = 3;
/** 一天的毫秒数。 */
const DAY = 86_400_000;

/** 我不办，别人就没法往下走的事。 */
const blocking = new Set<Task>([
  'approve',
  'cancel',
  'card',
  'name',
  'receive',
  'staffNo',
  'stuck',
]);

/** 日期离今天多远。已离职只剩交接的，日期已经发生，不算逾期。 */
export interface Urgency {
  days: number; // 相差几天
  kind: 'late' | 'later' | 'none' | 'now' | 'soon';
}

/** 蓝块为什么选这件。 */
export type Why = 'blocks' | 'day' | 'late' | 'none' | 'now';

/** 排好的今日。 */
export interface Plan {
  approve: TodayItem[]; // 等我批准，不含蓝块那件
  counts: { approve: number; late: number; mine: number; todo: number };
  first?: { item: TodayItem; why: Why }; // 蓝块
  todo: TodayItem[]; // 等我处理，不含蓝块那件
  wait: TodayItem[]; // 等别人
}

/** 按公司业务日算还有几天或过了几天。 */
export function urgency(item: TodayItem, today?: string): Urgency {
  const gap = Date.parse(item.day ?? '') - Date.parse(today ?? '');
  if (Number.isNaN(gap) || item.task === 'handover')
    return { days: 0, kind: 'none' };
  const days = Math.round(gap / DAY);
  if (days < 0) return { days: -days, kind: 'late' };
  if (days === 0) return { days, kind: 'now' };
  return { days, kind: days <= SOON ? 'soon' : 'later' };
}

/** 排在第几档，数字小的先做。 */
function rank(item: TodayItem, today?: string) {
  const { kind } = urgency(item, today);
  if (kind === 'late') return 0;
  if (kind === 'now') return 1;
  if (blocking.has(item.task)) return 2;
  return kind === 'none' ? 4 : 3;
}

/** 同一档里日期早的先做，没有日期的靠后。 */
function compare(a: TodayItem, b: TodayItem, today?: string) {
  const gap = rank(a, today) - rank(b, today);
  return gap || (a.day ?? '9999').localeCompare(b.day ?? '9999');
}

const whys: Why[] = ['late', 'now', 'blocks', 'day', 'none']; // 与档位一一对应

/** 分成蓝块、等我批准、等我处理、等别人，并数清件数。 */
export function arrange(items: TodayItem[], today?: string): Plan {
  const sorted = items.toSorted((a, b) => compare(a, b, today));
  const mine = sorted.filter((item) => item.group !== 'wait');
  const [item] = mine;
  const rest = mine.slice(1);
  const approve = mine.filter((row) => row.group === 'approve').length;
  return {
    approve: rest.filter((row) => row.group === 'approve'),
    // 总数含蓝块那件，和标题、说明里的件数对得上。
    counts: {
      approve,
      late: mine.filter((row) => rank(row, today) === 0).length,
      mine: mine.length,
      todo: mine.length - approve,
    },
    first: item && { item, why: whys[rank(item, today)] ?? 'none' },
    todo: rest.filter((row) => row.group === 'do'),
    wait: sorted.filter((row) => row.group === 'wait'),
  };
}

/** 公司时区里的今天。时区没读到或不认识时返回空，不用电脑自己的日期代替。 */
export function dayIn(zone?: string, now = new Date()) {
  if (!zone) return;
  try {
    return new Intl.DateTimeFormat('sv-SE', { timeZone: zone }).format(now);
  } catch {
    console.error('[今日] 公司时区无法识别');
  }
}
