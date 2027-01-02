// 员工状态和办理进度统一写成图形加文字，清单和详情共用。
import { $t } from '@vben/locales';

import { personnelLabel, personnelTone } from '#/api';

import { progressKey } from './roster-daily';

/** 一个状态：图形种类和文字。 */
export interface Mark {
  /** 问题、留意、完成、说明四种。 */
  kind: 'bad' | 'good' | 'note' | 'warn';
  /** 给人看的文字。 */
  text: string;
}

// 名册自有的两种受阻，词条不在公共进度里。
const blocked = new Set(['RESCHEDULE_BLOCKED', 'STAFF_CHECK']);

// 沿用公共词典的分类：出错和受阻是问题，办成是完成，其余只作说明。
function kind(group: 'progress' | 'status', value: string): Mark['kind'] {
  const tone = personnelTone(group, value);
  if (tone === 'red') return 'bad';
  return tone === 'green' ? 'good' : 'note';
}

/** 员工状态。待离职离最后工作日近，单独用留意。 */
export function statusMark(value?: string): Mark | undefined {
  if (!value) return;
  if (['LEAVING', '待离职'].includes(value))
    return { kind: 'warn', text: $t('personnel.progress_LEAVING') };
  return { kind: kind('status', value), text: personnelLabel('status', value) };
}

/** 办理进度。没有进度或进度名未收录时不占位置。 */
export function progressMark(value?: string): Mark | undefined {
  const key = progressKey(value ?? '');
  if (!value || !key) return;
  if (blocked.has(value))
    return { kind: 'bad', text: $t(`personnelRoster.${key}`) };
  // 已报到但实际日期受阻也要有人处理，公共分类里没有单独列出。
  const stuck = key === 'ARRIVAL_LOCKED';
  return {
    kind: stuck ? 'bad' : kind('progress', key),
    text: personnelLabel('progress', key),
  };
}
