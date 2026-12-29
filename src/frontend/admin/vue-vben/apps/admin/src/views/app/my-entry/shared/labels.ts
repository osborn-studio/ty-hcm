// 表单字段名只用于定位语言包，页面不展示内部名称。
import { $t } from '@vben/locales';

// 只在业务层翻译已知字段和材料类别。
export function entryLabel(key: string, suffix = '') {
  return $t('myEntry.' + key.replaceAll('.', '_') + suffix);
}

// 证件类型按名称显示，号码和姓名保留原文本。
export function entryValue(key: string, value?: string) {
  if (key !== 'identity.kind' || !value) return value;
  return entryLabel(['CN_ID', 'PASSPORT'].includes(value) ? value : 'OTHER');
}
