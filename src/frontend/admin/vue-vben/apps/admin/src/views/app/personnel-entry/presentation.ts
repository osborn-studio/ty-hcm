import type { EntryRow } from './list';

// 图 10 的查询区和单元格，接口中文状态按同一字典翻译。
import type { VbenFormSchema } from '#/adapter/form';

import { $t } from '@vben/locales';

import { personnelLabel } from '#/api';

import { columnWidth } from '../personnel/shared/personnel-grid';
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

// 这四种角色名前面补上「等」，单独放在进度下面也看得懂。
const waitingTitles = new Set([
  'waitIndependent',
  'waitLock',
  'waitOther',
  'waitPlan',
]);

// 现在等谁。办完的单子不用等人，这一行就不写。
export function waitingText(value?: string) {
  if (!value || value === '没有') return '';
  const key = waitingNames[value];
  if (!key) return value;
  return waitingTitles.has(key) ? $t(`osEntry.list.${key}`) : label(key);
}

// 日期受阻的两种进度都是要处理的问题，其余进度沿用公共状态。
export function blockedText(progress?: string) {
  if (progress === '改期受阻') return label('dateFailed');
  if (progress !== '已报到，实际日期受阻') return '';
  return personnelLabel('progress', progress);
}

// 办完的单子下一步只剩查看，写成没有要办的。
export function situationText(value?: string) {
  if (value === '查看') return $t('osEntry.list.nothing');
  return value || $t('osEntry.list.none');
}

// 代录后本人确认到哪一步。只有本人说有误是问题。
const confirmations: Record<
  string,
  { key: string; kind: 'bad' | 'good' | 'note' }
> = {
  本人已确认: { key: 'confirmed', kind: 'good' },
  本人未确认: { key: 'unconfirmed', kind: 'note' },
  本人说有误: { key: 'disputed', kind: 'bad' },
  已当面核对: { key: 'witnessed', kind: 'good' },
};

// 代录确认情况和填写人分两行显示。
export function filler(value?: string) {
  if (!value) return {};
  if (!value.startsWith('HR 代录'))
    return { name: $t('osEntry.list.selfFilled') };
  return {
    name: label('proxy'),
    status: confirmations[value.split('，')[1] ?? ''],
  };
}

// 等待人筛选与表格角色名称一致。
export function waitingChoices() {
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

// 相近的两项放在一格，第二项写在下面。表格在常见屏幕上不用横向拖。
const cells: { fields: string[]; width: number }[] = [
  { fields: ['employeeName', 'relationName'], width: 92 },
  { fields: ['position'], width: 130 },
  { fields: ['effectiveOn'], width: 108 },
  { fields: ['progress', 'waiting'], width: 140 },
  { fields: ['situation'], width: 170 },
  { fields: ['filledBy', 'owner'], width: 120 },
  { fields: ['actions'], width: 180 },
];

// 按服务端返回字段控制整列。格内两项各按自己的权限显示，标题取看得见的第一项。
export function columns(rows: EntryRow[]) {
  const visible = new Set<string>(visibleFields(rows));
  return cells.flatMap(({ fields, width }) => {
    const title = fields.find((field) => visible.has(field));
    if (!title) return [];
    return [
      {
        field: title,
        minWidth: columnWidth(width),
        showOverflow: false,
        slots: { default: fields[0] },
        title: label(title),
      },
    ];
  });
}
