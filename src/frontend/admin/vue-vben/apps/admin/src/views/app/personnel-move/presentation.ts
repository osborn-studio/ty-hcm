import type { Row } from './list';

// 图41按线稿列宽和查询控件排列，标签与传输值分开。
import type { VbenFormSchema } from '#/adapter/form';

import { $t } from '@vben/locales';

import { personnelLabel } from '#/api';

import { columnWidth } from '../personnel/shared/personnel-grid';
import { choices, fieldsFor, kinds, widths } from './list';

// 页面词条与公共枚举分别复用。
export function t(key: string, params: Record<string, number | string> = {}) {
  return $t(`personnelMove.${key}`, params);
}
type Choice = { label: string; value: string };

// 生成已注册的下拉字段。
function selector(fieldName: string, options: Choice[]): VbenFormSchema {
  return {
    component: 'Select',
    fieldName,
    label: t(fieldName),
    componentProps: {
      allowClear: true,
      showSearch: true,
      optionFilterProp: 'label',
      options,
    },
  };
}

// 完整姓名或工号、异动类型、门店和含首末日的日期。
export function schema(stores: Choice[]): VbenFormSchema[] {
  const types = typeChoices();
  return queryFields(types, stores);
}

// 类型按办理顺序提供。
function typeChoices() {
  return kinds.map((kind) => ({
    label: personnelLabel('move', kind),
    value: choices[kind][1],
  }));
}

// 表单字段和日期格式。
function queryFields(types: Choice[], stores: Choice[]): VbenFormSchema[] {
  return [
    {
      fieldName: 'keyword',
      component: 'Input',
      label: t('keyword'),
      componentProps: { allowClear: true, placeholder: t('search') },
    },
    selector('moveType', types),
    ...(stores.length > 0 ? [selector('storeId', stores)] : []),
    {
      fieldName: 'dates',
      component: 'RangePicker',
      label: t('effectiveOn'),
      componentProps: { valueFormat: 'YYYY-MM-DD' },
    },
  ];
}

// 长说明换行，操作与进度保留插槽。
export function columns(rows: Row[]) {
  return fieldsFor(rows).map((field) => ({
    field,
    title: t(field),
    minWidth: columnWidth(widths[field]),
    // 姓名加粗，样子在公共清单样式里。
    className: field === 'employeeName' ? 'os-name' : undefined,
    showOverflow: false,
    slots: ['actions', 'moveType', 'progress'].includes(field)
      ? { default: field }
      : undefined,
  }));
}
