import type { EntryRow } from './list';

// 图 10 的查询区和单元格，接口中文状态按同一字典翻译。
import type { VbenFormSchema } from '#/adapter/form';

import { $t } from '@vben/locales';

import { visibleFields } from './list';

export interface Choice {
  value: string; // 业务键
  label: string; // 获权名称
  company?: string; // 门店所属公司
  allowed?: string[]; // 所属公司门店的可填范围
}

// 本卡文案只用本地语言资源。
export function label(
  key: string,
  params: Record<string, number | string> = {},
) {
  return $t(`personnelEntry.${key}`, params);
}

// 服务器筛选值和展示简称分开使用。
const waitingNames: Record<string, string> = {
  '经办 HR': 'waitHr',
  员工本人: 'waitSelf',
  审批人: 'waitReview',
  到岗确认人: 'waitArrival',
  '另一位 HR': 'waitOther',
  负责处理的人: 'waitHandler',
  等系统核对: 'waitSystem',
  独立处置人: 'waitIndependent',
  '获权 HR、独立入职处置人': 'waitLock',
  '现经办 HR 或到岗确认人': 'waitPlan',
};

// 只读标签颜色和步骤一致。
export function waitingCell(value: string) {
  const key = waitingNames[value];
  const tones: Record<string, string> = {
    waitHr: 'cyan',
    waitSelf: 'orange',
    waitReview: 'blue',
    waitArrival: 'purple',
    waitHandler: 'red',
  };
  const fallback = value === '没有' ? '—' : value;
  return {
    text: key ? label(key) : fallback,
    color: tones[key ?? ''],
  };
}

// 代录确认情况和填写人分两行显示。
export function filler(value?: string) {
  if (!value) return {};
  if (!value.startsWith('HR 代录')) return { name: label('self') };
  const state = value.split('，')[1];
  const status: Record<string, string> = {
    本人已确认: 'confirmed',
    本人未确认: 'unconfirmed',
    本人说有误: 'disputed',
    已当面核对: 'witnessed',
  };
  return { name: label('proxy'), status: state ? status[state] : undefined };
}

// 等待人筛选与表格角色名称一致。
function waitingChoices() {
  const waiting = Object.entries(waitingNames).map(([value, key]) => ({
    value,
    label: label(key),
  }));
  return waiting;
}

// 查询选项由页面提供，字段值使用目录原键。
export function queryFields(
  companies: Choice[],
  stores: Choice[],
): VbenFormSchema[] {
  const waiting = waitingChoices();
  return [
    {
      fieldName: 'keyword',
      component: 'Input',
      label: label('keyword'),
      componentProps: { allowClear: true },
    },
    ...(companies.length > 0 ? [selector('companyKey', companies)] : []),
    ...(stores.length > 0 ? [selector('storeId', stores)] : []),
    selector('waiting', waiting),
    {
      fieldName: 'dates',
      component: 'RangePicker',
      label: label('dates'),
      componentProps: { valueFormat: 'YYYY-MM-DD' },
    },
  ];
}

// 下拉选项按名称检索。
function selector(fieldName: string, options: Choice[]): VbenFormSchema {
  return {
    fieldName,
    component: 'Select',
    label: label(fieldName),
    componentProps: {
      options,
      showSearch: true,
      optionFilterProp: 'label',
      allowClear: true,
    },
  };
}

// 按服务端返回字段控制整列。长情况说明和按钮允许换行。
export function columns(rows: EntryRow[]) {
  return visibleFields(rows).map((field) => column(field));
}

// 各列宽度及自定义单元格。
const widths = {
  employeeName: 98,
  position: 150,
  relationName: 84,
  effectiveOn: 112,
  progress: 100,
  waiting: 95,
  situation: 205,
  filledBy: 114,
  owner: 100,
  actions: 204,
};
const custom = new Set([
  'actions',
  'filledBy',
  'position',
  'progress',
  'waiting',
]);
function column(field: keyof typeof widths) {
  return {
    field,
    title: label(field),
    minWidth: widths[field],
    showOverflow: false,
    slots: custom.has(field) ? { default: field } : undefined,
  };
}
