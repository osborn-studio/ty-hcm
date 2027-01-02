// 页面文案和获准业务值。未知枚举不显示技术代码。
import { $t } from '@vben/locales';

import zh from '#/locales/langs/zh-CN/personnelDesk.json';

// 本卡语言包。
export function t(key: string) {
  return $t(`personnelDesk.${key}`);
}

// 几个名称连成一句，分隔符按语言取。
export function listText(items: string[]) {
  let text = items[0] ?? '';
  for (const b of items.slice(1))
    text = $t('osEntry.approval.joiner', { a: text, b });
  return text;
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

// 核验结果和银行卡自动比对的项目。
const results = new Set([
  'bankVerified',
  'CARD_BANK',
  'CARD_HOLDER',
  'CARD_NUMBER',
  'materials',
  'registration',
]);

/** 核对结果的图形：通过是对勾，不一致和过期是问题，其余是说明。不是结果的项目不带图形。 */
export function resultKind(key: string, value: unknown) {
  if (!value || !results.has(key)) return;
  if (value === true || ['MATCH', 'PASSED', '已核验'].includes(String(value)))
    return 'good' as const;
  return ['DIFFERENCE', 'EXPIRED'].includes(String(value))
    ? ('bad' as const)
    : ('note' as const);
}
