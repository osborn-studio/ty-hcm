// 表单字段名只用于定位语言包，页面不展示内部名称。
import { $t } from '@vben/locales';

// 只在业务层翻译已知字段和材料类别，文字里有数量或姓名时一并传入。
export function entryLabel(
  key: string,
  suffix = '',
  values?: Record<string, number | string>,
) {
  const name = `${key.replaceAll('.', '_')}${suffix}`;
  return values ? $t(`myEntry.${name}`, values) : $t(`myEntry.${name}`);
}

// 证件类型按名称显示，号码和姓名保留原文本。
export function entryValue(key: string, value?: string) {
  if (key !== 'identity.kind' || !value) return value;
  return entryLabel(['CN_ID', 'PASSPORT'].includes(value) ? value : 'OTHER');
}
