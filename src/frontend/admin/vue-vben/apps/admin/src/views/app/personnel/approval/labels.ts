// 页面文案和获准业务值。未知枚举不显示技术代码。
import { $t } from '@vben/locales';

import zh from '#/locales/langs/zh-CN/personnelDesk.json';

// 本卡语言包。
export function t(key: string) {
  return $t(`personnelDesk.${key}`);
}

// 枚举字段与自由文本分开处理。
const enums = new Set([
  'candidatePhotoState',
  'CARD_BANK',
  'CARD_HOLDER',
  'CARD_NUMBER',
  'change',
  'comparison',
  'confirmation',
  'documentType',
  'lockCheck',
  'materials',
  'mode',
  'numberCheck',
  'proxyReason',
  'recheck',
  'registration',
  'replacement',
  'seat',
  'selected',
  'state',
  'subjectPhotoState',
  'verdict',
]);

// 仅翻译约定的业务枚举，姓名、工号、说明等原样显示。
export function display(
  key: string,
  value: boolean | number | string | undefined,
) {
  if (value === true) return t('verified');
  if (value === false || value === undefined || value === '') return '';
  if (typeof value !== 'string' || !enums.has(key)) return String(value);
  if (Object.hasOwn(zh, value)) return t(value);
  return /^[A-Z_]+$/.test(value) ? '' : value;
}

// 对照中的证件类型、编制方式只使用已登记的业务名称，号码、姓名等原样保留。
export function displayComparison(key: string, value?: string) {
  if (!value) return value;
  return enums.has(key) ? display(key, value) : value;
}
