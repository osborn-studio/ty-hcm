// 保存没通过时逐项说清哪里不对、怎么改。
// 后台只回“请核对填写内容”，不说是哪一项，这里照后台已有的规则在本地找出来。
// 只在没通过之后才用，不另外拦住保存。
import type { EntryData } from './shared/fields';

import { entryLabel } from './shared/labels';
import { text } from './words';

type Values = EntryData['values'];
type Check = (values: Values) => string | undefined; // 没有问题时不返回

const digits = /^\d+$/;
const weights = [7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2];

// 出生日期必须真实存在，例如 2 月 30 日不通过。
function realDay(compact: string) {
  const day = compact.replace(/^(\d{4})(\d{2})(\d{2})$/, '$1-$2-$3');
  const time = Date.parse(`${day}T00:00:00Z`);
  return (
    !Number.isNaN(time) && new Date(time).toISOString().slice(0, 10) === day
  );
}

// 最后一位由前 17 位算出，输错一位就对不上。
function checked(number: string) {
  const sum = weights.reduce((total, w, i) => total + w * Number(number[i]), 0);
  return number.at(-1)?.toUpperCase() === '10X98765432'[sum % 11];
}

// 居民身份证依次看位数、写法和校验位，一次只说一处。
function resident(number: string) {
  if (number.length !== 18)
    return text('identityLength', { count: number.length });
  if (!/^\d{17}[\dX]$/i.test(number)) return text('identityFormat');
  return realDay(number.slice(6, 14)) && checked(number)
    ? undefined
    : text('identityCheck');
}

// 证件号不去空格，后台按原文核对。
const identity: Check = (values) => {
  const number = values['identity.number'] ?? '';
  if (!number) return;
  if (number !== number.trim()) return text('identitySpace');
  return values['identity.kind'] === 'CN_ID' ? resident(number) : undefined;
};

// 手机号里的空格、横线和括号后台会去掉，不算错。
const phone: Check = ({ phone: value }) => {
  if (!value) return;
  const number = value.replaceAll(/[\s()+-]/g, '');
  if (!digits.test(number)) return text('phoneDigits');
  return number.length < 4 || number.length > 15
    ? text('phoneLength')
    : undefined;
};

// 卡号只允许用空格分隔。
const card: Check = (values) => {
  const number = (values['bank.number'] ?? '').replaceAll(' ', '');
  if (!number) return;
  if (!digits.test(number)) return text('bankDigits');
  return number.length < 12 || number.length > 19
    ? text('bankLength', { count: number.length })
    : undefined;
};

// 名称按字数算，不按字节算。
function tooLong(key: string, limit: number, message: string): Check {
  return (values) =>
    [...(values[key] ?? '').trim()].length > limit ? text(message) : undefined;
}

// 成对的内容只填了一半时，提示落在空着的那一项。
function half(key: string, other: string): Check {
  return (values) =>
    !values[key]?.trim() && values[other]?.trim()
      ? text('pair', { name: entryLabel(other) })
      : undefined;
}

// 每一项按顺序核对，先说最明显的问题。
const rules: Record<string, Check[]> = {
  name: [tooLong('name', 120, 'nameLong')],
  phone: [phone],
  'identity.kind': [half('identity.kind', 'identity.number')],
  'identity.number': [identity],
  'bank.name': [
    half('bank.name', 'bank.number'),
    tooLong('bank.name', 60, 'bankNameLong'),
  ],
  'bank.number': [half('bank.number', 'bank.name'), card],
};

// 本地看不出问题时，只提示后台另有规定的两处。
const doubts: Record<string, Check[]> = {
  phone: [
    (values) =>
      values.phone?.startsWith('+') ? text('phoneRegion') : undefined,
  ],
  'identity.number': [
    (values) =>
      values['identity.number'] && values['identity.kind'] !== 'CN_ID'
        ? text('identityOther')
        : undefined,
  ],
};

// 只核对现在能改的项目，提示里不带填写的原文。
function review(
  data: EntryData,
  list: Record<string, Check[]>,
  saved: Values = {},
) {
  const result: Record<string, string> = {};
  for (const [key, checks] of Object.entries(list)) {
    if (!data.allowed.includes(key)) continue;
    // 已经存过的内容通过过核对，没改就不怀疑它。
    if (saved[key] && saved[key] === data.values[key]) continue;
    const message = checks.map((check) => check(data.values)).find(Boolean);
    if (message) result[key] = message;
  }
  return result;
}

/** 找出填得不对的项目和改法，找不出来就返回空，不猜。 */
export function entryMistakes(data: EntryData, saved: Values = {}) {
  const found = review(data, rules);
  return Object.keys(found).length > 0 ? found : review(data, doubts, saved);
}
