// 图 10 的查询、页签和可见操作，目录键及版本始终使用原文。
import type { Detail } from './issue';

import type { PersonnelGroups, PersonnelResult } from '#/api';

import zh from '../../../locales/langs/zh-CN/personnelEntry.json';

// 统一从生成返回类型获取列表行。
type Reply = PersonnelResult<PersonnelGroups['entry']['ListPersonnelEntries']>;
export type EntryRow = Partial<NonNullable<Reply['items']>[number]>;
export type Filters = Parameters<
  PersonnelGroups['entry']['ListPersonnelEntries']
>[0];

// 页签传输值为后端约定的中文名。
const groups = [
  'all',
  'draft',
  'employee',
  'hr',
  'approval',
  'arrival',
  'entered',
  'cancelled',
] as const;
export function entryTabs(counts: Record<string, string> = {}) {
  return groups.map((name) => ({
    key: zh[name],
    name,
    count: counts[zh[name]],
  }));
}

// 仅保留非空查询值，日期控件以公司当地日期文本交付。
export function entryFilters(values: Record<string, unknown>) {
  const out: Filters = {};
  for (const field of [
    'keyword',
    'companyKey',
    'storeId',
    'waiting',
  ] as const) {
    const value = values[field];
    if (typeof value === 'string' && value.trim()) out[field] = value.trim();
  }
  // 起止日期均含当天。
  const range = values.dates;
  if (Array.isArray(range) && range.length === 2) {
    [out.from, out.to] = range;
  }
  return out;
}

// 首页不使用旧快照。切换页签时由网格回到第一页。
export function pageRequest(
  filters: Filters,
  tab: string,
  paging: Filters,
  snapshot?: string,
) {
  return {
    ...filters,
    ...paging,
    ...(tab === zh.all ? {} : { tab }),
    ...(paging.page === 1 ? {} : { snapshot }),
  };
}

// 线稿顺序。门店和岗位只展示各自获权部分。
const fields = [
  'employeeName',
  'position',
  'relationName',
  'effectiveOn',
  'progress',
  'waiting',
  'situation',
  'filledBy',
  'owner',
  'actions',
] as const;
export function visibleFields(rows: EntryRow[]) {
  return fields.filter((field) =>
    rows.some((row) => {
      if (field === 'position')
        return row.storeName !== undefined || row.positionName !== undefined;
      if (field === 'actions') return entryActions(row).length > 0;
      return row[field] !== undefined;
    }),
  );
}

// 同一个查验页涵盖到岗、对不上、按实改期和未入职。
const arrivals = new Set(['ACTUAL_DATE', 'ARRIVED', 'MISMATCH', 'NO_SHOW']);
export function actionKey(action: string) {
  return arrivals.has(action) ? 'ARRIVED' : action;
}

// 只留接口给出、页面也有入口的动作。
export function entryActions(row: EntryRow) {
  const actions = new Set<string>();
  for (const action of row.actions ?? []) {
    // 结果未明时，仅提供只读入口。
    if (
      row.progress === '正在核对结果' &&
      !['QUERY', 'QUERY_DATE', 'VIEW'].includes(action)
    )
      continue;
    const key = actionKey(action);
    if (/^[A-Z_]+$/.test(key) && Object.hasOwn(zh, key)) actions.add(key);
  }
  return [...actions];
}

// 只显示经办人获权看见的退回说明。
export function returnNotes(reasons: Record<string, string> = {}) {
  const lines = Object.values(reasons).flatMap((value) => value.split('\n'));
  return [...new Set(lines.map((line) => line.trim()).filter(Boolean))];
}

// 经办详情只接受按权返回的已清除标记，避免把其他字段或历史内容当作清除原因展示。
export function clearedFields(cleared: Record<string, string> = {}) {
  const fields = new Set([
    'bank.holder',
    'bank.name',
    'bank.number',
    'bank.photo',
    'BANK_CARD',
    'ID_BACK',
    'ID_BOTH',
    'ID_FRONT',
    'ID_INFO',
    'identity.expiry',
    'identity.kind',
    'identity.number',
    'identity.photo',
    'name',
    'phone',
    'registration',
  ]);
  return Object.entries(cleared).flatMap(([field, value]) =>
    fields.has(field) && /^已清除 \d{4}-\d{2}-\d{2}$/.test(value)
      ? [{ field, value }]
      : [],
  );
}

interface Retained {
  field: string; // 资料项
  item?: string; // 默认遮住的项目，用于点「查看」
  tail?: string; // 遮住后可以显示的后四位
  value: string; // 可直接显示的内容
}

// 证件号和卡号只认遮住的一组，已清除的项目不再显示。
function retainedFields(row: Partial<Detail>): Retained[] {
  const keys = ['identity.kind', 'identity.number', 'bank.name', 'bank.number'];
  return keys.flatMap((field): Retained[] => {
    if (row.cleared?.[field]) return [];
    if (field.endsWith('.number')) {
      const tail = row.masked?.[field];
      return tail === undefined
        ? []
        : [{ field, value: '', item: field, tail }];
    }
    const value = row.values?.[field];
    return value ? [{ field, value }] : [];
  });
}

// 详情按原单返回的字段和材料逐个投影，禁止借用核验或当前在职记录。
export function retainedEntry(row: Partial<Detail>, caseId?: string) {
  const fields = retainedFields(row);
  const photos = (row.originals ?? []).flatMap(
    ({ assetId, edition, category }) => {
      if (!caseId || !assetId || !edition || !category) return [];
      if (
        !['BANK_CARD', 'ID_BACK', 'ID_BOTH', 'ID_FRONT', 'ID_INFO'].includes(
          category,
        )
      )
        return [];
      const field = category === 'BANK_CARD' ? 'bank.photo' : 'identity.photo';
      if (row.cleared?.[field]) return [];
      return [{ category, target: { caseId, assetId, edition } }];
    },
  );
  return { fields, photos };
}
