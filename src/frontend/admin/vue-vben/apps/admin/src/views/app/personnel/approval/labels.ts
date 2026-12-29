// 页面文案和获准业务值。未知枚举不显示技术代码。
import { $t } from '@vben/locales';

import zh from '#/locales/langs/zh-CN/personnelDesk.json';

// 本卡语言包。
export function t(key: string) {
  return $t(`personnelDesk.${key}`);
}

// 仅翻译约定的业务枚举，姓名、工号、说明等原样显示。
export function display(
  key: string,
  value: boolean | number | string | undefined,
) {
  if (value === true) return t('verified');
  if (value === false || value === undefined || value === '') return '';
  if (
    typeof value !== 'string' ||
    ![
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
    ].includes(key)
  )
    return String(value);
  if (Object.hasOwn(zh, value)) return t(value);
  return /^[A-Z_]+$/.test(value) ? '' : value;
}
