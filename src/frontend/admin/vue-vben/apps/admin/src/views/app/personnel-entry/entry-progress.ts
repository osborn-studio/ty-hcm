// 入职详情的步骤、缺项和主按钮，只换算单据已有的阶段、记录和动作。
import type { OsStep } from '../../../components/os/os-steps.vue';

import { $t } from '@vben/locales';

import { companion } from './companion';

// 公司当地时间的办理记录。
export interface EntryRecord {
  action?: string; // 办理动作
  actor?: string; // 办理人
  at?: string; // 年月日开头的当地时间
}
// 步骤说明用到的三样内容。
interface StepFacts {
  day?: string; // 入职日期
  records: EntryRecord[]; // 按时间先后
  waiting?: string; // 现在等谁
}
export interface MissingItem {
  key: string; // 资料字段
  reason: string; // 退回或存疑的原因，没有就是还没交
}
export interface CheckRow {
  key: string; // 资料分组
  missing: MissingItem[]; // 空的表示这一组已交
}

// 六步的先后，名称在语言文件里。
const order = ['issue', 'fill', 'verify', 'approve', 'report', 'apply'];

// 每个阶段停在哪一步。已入职是六步都办完，取消的单子不在步骤上。
const stages: Record<string, number> = {
  APPLIED: 6,
  ARRIVAL: 4,
  ARRIVAL_LOCKED: 4,
  ARRIVAL_PLAN: 4,
  BLOCKED: 3,
  DATE_FAILED: 4,
  DATE_PENDING: 4,
  DATE_RETURNED: 4,
  DATE_STOPPED: 4,
  DATE_WITHDRAWN: 4,
  DRAFT: 0,
  FAILED: 5,
  FILL: 1,
  PENDING: 3,
  RETURNED: 2,
  SUPPLEMENT: 1,
  VERIFY: 2,
  WITHDRAWN: 2,
};

// 详情没读到时，先按清单页签显示。
const tabs: Record<string, number> = {
  审批中: 3,
  已入职: 6,
  待到岗: 4,
  待发起: 0,
  等员工: 1,
  '等 HR 核验': 2,
};

// 认不出来就不给步骤，不猜。
export function entryPosition(stage?: string, tab?: string) {
  return stage ? stages[stage] : tabs[tab ?? ''];
}

// 前四步办完时留下的动作，代录交件也算本人补资料这一步。
const marks: Record<string, string[]> = {
  approve: ['审批通过'],
  fill: ['提交资料', '提交代录'],
  issue: ['发起入职'],
  verify: ['提交审批'],
};

// 同一动作办过几次时写最后一次，没有记录就不写。
function doneNote(key: string, records: EntryRecord[]) {
  const last = records.findLast(({ action }) =>
    marks[key]?.includes(action ?? ''),
  );
  const day = last?.at?.slice(0, 10);
  if (!day) return;
  return last?.actor ? $t('osEntry.detail.by', { day, name: last.actor }) : day;
}

// 办完的写谁哪天办的，正在办的写等谁，没到的写已知的日期。
function stepNote(key: string, state: OsStep['state'], facts: StepFacts) {
  if (state === 'now') return facts.waiting || undefined;
  if (key === 'report') return facts.day || undefined;
  if (state === 'done') return doneNote(key, facts.records);
  return key === 'apply' ? $t('osEntry.detail.auto') : undefined;
}

// 停在第几步由阶段决定，前面的都算办完。
export function entrySteps(position: number, facts: StepFacts): OsStep[] {
  return order.map((key, index) => {
    const later = index === position ? 'now' : 'wait';
    const state = index < position ? 'done' : later;
    return {
      key,
      note: stepNote(key, state, facts),
      state,
      title: $t(`osEntry.detail.${key}`),
    };
  });
}

// 清单的当前情况里会列出有权查看的缺项，名称由服务端约定。
const itemKeys: Record<string, string> = {
  其他材料: 'materials',
  入职登记表: 'registration',
  姓名: 'name',
  开户银行: 'bank.name',
  手机号: 'phone',
  持卡人: 'bank.holder',
  用工安排: 'arrangement',
  证件号码: 'identity.number',
  证件照片: 'identity.photo',
  证件类型: 'identity.kind',
  银行卡号: 'bank.number',
  银行卡照片: 'bank.photo',
};

// 括号里的原因也有顿号和逗号，只在括号外面拆开，遇到括号外的逗号就停。
function splitItems(text: string) {
  const items = [''];
  let depth = 0;
  for (const char of text) {
    if (char === '（') depth++;
    if (char === '）') depth--;
    if (depth === 0 && char === '，') break;
    if (depth === 0 && char === '、') items.push('');
    else items[items.length - 1] += char;
  }
  return items;
}

// 只认约定的名称，其余文字不当成缺项。
export function missingItems(situation = ''): MissingItem[] {
  const text = situation.split('，待补：')[1];
  if (!text) return [];
  return splitItems(text).flatMap((item) => {
    const [name = '', ...rest] = item.split('（');
    const key = itemKeys[name];
    const reason = rest.join('（').replace(/）$/, '');
    return key ? [{ key, reason }] : [];
  });
}

// 前四组是交件时必填的，后三组只有被列为缺项时才出现。
const groups: { always?: boolean; items: string[]; key: string }[] = [
  {
    key: 'personal',
    always: true,
    items: ['name', 'identity.kind', 'identity.number'],
  },
  { key: 'contact', always: true, items: ['phone'] },
  {
    key: 'bank',
    always: true,
    items: ['bank.name', 'bank.number', 'bank.photo', 'bank.holder'],
  },
  { key: 'photo', always: true, items: ['identity.photo'] },
  { key: 'registration', items: ['registration'] },
  { key: 'files', items: ['materials'] },
  { key: 'terms', items: ['arrangement'] },
];

// 本人交件以后必填项都齐了。之前只列缺的，没列的可能是没有权限看。
export function checklist(
  position: number | undefined,
  missing: MissingItem[],
): CheckRow[] {
  if (position === undefined) return [];
  return groups.flatMap(({ always, items, key }) => {
    // 按填写的先后列，不按服务端的内部名称排序
    const left = items.flatMap((name) =>
      missing.filter((item) => item.key === name),
    );
    const shown = left.length > 0 || (always && position >= 2);
    return shown ? [{ key, missing: left }] : [];
  });
}

// 轮到自己时该做的那一步，按先后取第一个。改安排、取消和撤回都不算。
const mainActions = [
  'REVIEW_NAME',
  'VERIFY',
  'SUBMIT',
  'ARRIVED',
  'VERIFY_DATE',
  'WITNESS',
  'EDIT',
  'ENTER',
  'EDIT_PROXY',
  'APPROVE',
  'CONTINUE',
  'REASSIGN',
  'LOOKUP',
  'CONTINUE_DATE',
  'QUERY_DATE',
  'TAKE_OVER',
  'QUERY',
];

// 核验、补交、送审和同名核对打开的是同一个面板，只留一个入口。
export function splitActions(actions: string[]) {
  const primary = mainActions.find((action) => actions.includes(action));
  const verifying = primary && companion(primary) === 'verify';
  const others = actions.filter(
    (action) =>
      ![primary, 'VIEW'].includes(action) &&
      !(verifying && companion(action) === 'verify'),
  );
  return { others, primary };
}
