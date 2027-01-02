// 今日里的每句话。件数、日期和姓名代进词条，后端的中文状态按词条翻译。
import type { Plan } from './order';
import type { TodayItem } from './rows';

import { $t, i18n } from '@vben/locales';

import { personnelLabel } from '#/api';
import { dayText } from '#/components/os';
import zh from '#/locales/langs/zh-CN/personnel.json';

import { urgency } from './order';

/** 本页词条。 */
export function t(key: string, values: Record<string, number | string> = {}) {
  return $t(`osToday.${key}`, values);
}

/** 后端写的等待角色对应的词条。 */
const people: Record<string, string> = {
  '经办 HR': 'handler',
  员工本人: 'employee',
  审批人: 'approver',
  到岗确认人: 'arrival',
  '另一位 HR': 'otherHr',
  负责处理的人: 'resolver',
  等系统核对: 'system',
  系统: 'system',
  独立处置人: 'independent',
  '获权 HR、独立入职处置人': 'lock',
  '现经办 HR 或到岗确认人': 'plan',
  生效确认人: 'effect',
  离职确认人: 'exit',
};

/** 后端给的异动类型，只认词典里有的。 */
const moves = new Set(
  Object.entries(zh).flatMap(([key, text]) =>
    key.startsWith('move_') ? [text] : [],
  ),
);

/** 什么单据。异动写具体类型，其他沿用待办页的名称。 */
function matterText({ matter, note }: TodayItem) {
  if (note && moves.has(note)) return inline(personnelLabel('move', note));
  if (['ENTRY', 'EXIT', 'MOVE'].includes(matter)) return t(`matter.${matter}`);
  return inline($t(matter ? `personnelDesk.${matter}` : 'personnelDesk.title'));
}

/** 英文名称放在句子中间时，首字母小写。 */
function inline(text: string) {
  return text.charAt(0).toLowerCase() + text.slice(1);
}

/** 这一行是什么事。没有权限看姓名时写「一位员工」。 */
export function titleOf(item: TodayItem) {
  return t(`task.${item.task}`, {
    matter: matterText(item),
    name: item.name || t('someone'),
  });
}

/** 现在等谁。没登记的角色照后端原文写。 */
export function waitingText(item: TodayItem) {
  if (item.task === 'handover') return t('waiting', { who: t('who.handover') });
  const key = people[item.waiting ?? ''];
  const who = key ? t(`who.${key}`) : item.waiting;
  return who ? t('waiting', { who }) : '';
}

/** 日期和紧急程度，没有日期时返回空。 */
export function dateText(item: TodayItem, today?: string) {
  if (!item.day) return;
  const day = today ? dayText(item.day, today) : item.day;
  const date = t(`date.${item.dated}`, { day });
  const { days, kind } = urgency(item, today);
  // 逾期写过了几天；明天不用再写还有一天。
  if (kind === 'late')
    return { kind: 'bad', text: t('date.late', { date, n: days }) } as const;
  if (kind === 'soon' && days > 1)
    return { kind: 'warn', text: t('date.soon', { date, n: days }) } as const;
  const near = kind === 'now' || kind === 'soon';
  return { kind: near ? 'warn' : undefined, text: date } as const;
}

/** 蓝块里说明为什么先做这件，再补上卡住的原因和门店岗位。 */
export function reasonOf(
  { item, why }: NonNullable<Plan['first']>,
  today?: string,
) {
  const date = dateText(item, today)?.text ?? '';
  const stop = i18n.global.locale.value === 'zh-CN' ? '。' : '. ';
  const more = [item.blockedReason, item.place].filter(Boolean);
  return [t(`why.${why}`, { date }), ...more.map((text) => `${text}${stop}`)]
    .join(stop === '。' ? '' : ' ')
    .trim();
}

/** 说明行：今天几号、周几，几件要批准、几件要处理。 */
export function aboutOf({ counts, wait }: Plan, today?: string) {
  const { approve, todo } = counts;
  const day = today ? dayLine(today) : '';
  if (approve && todo) return day + t('about.both', { approve, todo });
  if (approve) return day + t('about.approve', { approve });
  if (todo) return day + t('about.todo', { todo });
  return wait.length > 0 ? day + t('about.wait', { wait: wait.length }) : day;
}

/** 今天的日期写月、日和周几。 */
function dayLine(today: string) {
  const locale = i18n.global.locale.value;
  const format = (options: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(locale === 'zh-CN' ? 'zh-CN' : 'en-GB', {
      ...options,
      timeZone: 'UTC',
    }).format(new Date(today));
  const day =
    locale === 'zh-CN'
      ? `${Number(today.slice(5, 7))} 月 ${Number(today.slice(8, 10))} 日`
      : format({ day: 'numeric', month: 'short' });
  return t('about.day', { day, week: format({ weekday: 'short' }) });
}

/** 标题写现在的情况。没读全时不说「没有逾期」，也不把读到的当全部。 */
export function headline({ counts }: Plan, whole: boolean, today?: string) {
  const { late, mine } = counts;
  if (mine === 0) return t(whole ? 'title.none' : 'title.nonePart');
  if (!whole) return t('title.part', { n: mine });
  if (!today) return t('title.plain', { n: mine });
  return late > 0
    ? t('title.late', { late, n: mine })
    : t('title.calm', { n: mine });
}
