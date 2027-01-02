// 图18 的表单和业务文案，复用填写页已有证件名称。
import type { VbenFormSchema } from '#/adapter/form';

import { $t } from '@vben/locales';

// 单卡语言包。
export function t(key: string, params: Record<string, string> = {}) {
  return $t(`personnelArrival.${key}`, params);
}

// 注册组件使用日期原文，避免浏览器时区换日。
export function field(
  fieldName: string,
  component: 'DatePicker' | 'Input' | 'Textarea',
  disabled = false,
): VbenFormSchema {
  const date = component === 'DatePicker';
  return {
    component,
    fieldName,
    label: t(fieldName),
    rules: 'required',
    componentProps: date
      ? { valueFormat: 'YYYY-MM-DD', disabled }
      : { maxlength: 500, disabled },
    formItemClass: 'col-span-full',
  };
}

// 结果名称由业务前端提供，不输出内部代码。
export function status(value: string) {
  if (value === 'LOCKED') return t('locked');
  return t(
    ['APPLIED', 'BLOCKED', 'CANCELLED'].includes(value) ? value : 'unknown',
  );
}

// 只是读取失败时不存在结果待确认，改用统一的没有读到说明。
export function unread(message: string) {
  return message === $t('personnel.unknown') ? '' : message;
}
