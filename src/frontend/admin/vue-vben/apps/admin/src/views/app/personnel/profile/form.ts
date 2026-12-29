// 资料更正只挂载当前申请需要的控件。
import type { VbenFormSchema } from '#/adapter/form';

import type { Field, Target } from './change';

import { $t } from '@vben/locales';

// 本卡文案。
export function label(key: string) {
  return $t(`personnelProfile.${key}`);
}

// 原件类型采用业务名称。
export function documentName(kind?: string) {
  return ['CN_ID', 'PASSPORT'].includes(kind ?? '')
    ? label(kind!)
    : $t('personnelDetail.otherDocument');
}

// 使用注册表单组件，避免浏览器记住证件和卡号。
function input(fieldName: string, key: string, maxlength = 64): VbenFormSchema {
  return {
    component: 'Input',
    fieldName,
    label: label(key),
    rules: 'required',
    componentProps: { maxlength, autocomplete: 'off' },
  };
}

// 可选证件类型不显示后台枚举。
function kindField(target: Target): VbenFormSchema {
  const options = ['CN_ID', 'PASSPORT'].map((value) => ({
    value,
    label: label(value),
  }));
  return {
    fieldName: 'kind',
    component: 'Select',
    label: label('kind'),
    rules: 'selectRequired',
    defaultValue: target.kind || 'CN_ID',
    componentProps: { options },
  };
}

// 过期说明按业务日校验。
function expiryFields(target: Target): VbenFormSchema[] {
  const show = (values: Record<string, unknown>) =>
    !!values.expiry && String(values.expiry) < (target.today ?? '');
  return [
    {
      fieldName: 'expiry',
      component: 'DatePicker',
      label: label('expiry'),
      rules: 'required',
      componentProps: { valueFormat: 'YYYY-MM-DD', class: 'w-full' },
    },
    {
      ...input('expiryNote', 'expiryNote', 500),
      rules: undefined,
      dependencies: { triggerFields: ['expiry'], show },
    },
  ];
}

// 缺证件的工作还需要核实本人。
function documents(target: Target): VbenFormSchema[] {
  const schema = [
    kindField(target),
    input('value', 'ID'),
    ...expiryFields(target),
  ];
  if (target.missing)
    schema.push({
      component: 'Checkbox',
      fieldName: 'verified',
      label: label('verified'),
    });
  return schema;
}

// 只允许发起单项修改。
export function schemaFor(field: Field, target: Target) {
  if (field === 'ID') return documents(target);
  if (field === 'CARD')
    return [input('number', field, 32), input('bank', 'bank', 60)];
  return [input(field === 'NAME' ? 'value' : 'phone', field)];
}

// 原因与材料分开排版。
export const reasonSchema = () => [input('reason', 'reason', 500)];
