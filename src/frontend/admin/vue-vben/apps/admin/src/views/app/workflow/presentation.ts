// 通用流程的展示写法：没有值写清楚，状态配图形，改了什么并排列出。
import type { WorkForm } from '#/api/composables/enterprise-workflow';

import { timeLabel } from '../access/direct';
import { differences } from './requests';

// 当前语言的词条。
type Say = (key: string) => string;

// 一项资料。空值在这里写成「没有记录」，不画横线。
export function fact(say: Say, key: string, value?: null | number | string) {
  const empty = value === undefined || value === null || value === '';
  return { key, label: say(key), value: empty ? say('none') : value };
}

// 办理时间没有返回时同样写清楚。写到秒就够，不写后面的小数。
export function timeText(say: Say, value?: string, locale?: string) {
  const text = value ? timeLabel(value, locale) : say('none');
  return text.replace(/(:\d{2})\.\d+/u, '$1');
}

// 受阻才用红色，办成用对勾，其余只作说明。
export function stateKind(value?: string) {
  if (value === 'BLOCKED') return 'bad' as const;
  const done = ['APPLIED', 'APPROVED', 'COMPLETED'].includes(value ?? '');
  return done ? ('good' as const) : ('note' as const);
}

// 负责人只说有没有，不能用人员编号冒充姓名。
function sideText(say: Say, key: string, value: string, form?: WorkForm) {
  if (key === 'leader' && form?.clearLeader) return say('leaderCleared');
  if (!value) return say('none');
  if (key === 'leader') return say('leaderUnreadable');
  return key === 'kind' ? say(value) : value;
}

// 两份内容的差别，给变化表用。
export function changeRows(say: Say, old?: WorkForm, next?: WorkForm) {
  return differences(old, next).map(({ after, before, key }) => ({
    after: sideText(say, key, after, next),
    before: sideText(say, key, before, old),
    label: say(key),
  }));
}
