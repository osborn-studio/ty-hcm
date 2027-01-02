// 图45查询项与表格列。
import type { Choice } from '../personnel-entry/presentation';
import type { Row } from './list';

import { $t } from '@vben/locales';

import { columnWidth } from '../personnel/shared/personnel-grid';
import { queryFields } from '../personnel-entry/presentation';
import { fieldsFor, widths } from './list';

// 离职专用词条。
export function t(key: string, params: Record<string, number | string> = {}) {
  return $t(`personnelExit.${key}`, params);
}

// 沿用入职的目录选择和日期范围控件。
export function schema(companies: Choice[], stores: Choice[]) {
  const fields = queryFields(companies, stores).filter(
    (x) => x.fieldName !== 'waiting',
  );
  for (const item of fields) {
    if (item.fieldName === 'dates') item.label = t('effectiveOn');
    if (item.fieldName === 'keyword') {
      item.label = t('keyword');
      item.componentProps = { allowClear: true, placeholder: t('search') };
    }
  }
  return fields;
}

// 这些列有自己的画法，其余直接显示原文。
const custom = new Set([
  'actions',
  'effectiveOn',
  'exitReason',
  'progress',
  'situation',
]);
// 操作与当前情况都允许换行。
export function columns(rows: Row[]) {
  return fieldsFor(rows).map((field) => ({
    field,
    title: t(field),
    minWidth: columnWidth(widths[field]),
    // 姓名加粗，样子在公共清单样式里。
    className: field === 'employeeName' ? 'os-name' : undefined,
    showOverflow: false,
    slots: custom.has(field) ? { default: field } : undefined,
  }));
}
