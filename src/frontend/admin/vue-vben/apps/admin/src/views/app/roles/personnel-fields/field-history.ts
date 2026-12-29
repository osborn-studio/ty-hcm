// 修改记录只组装查询与只读展示行，不提供修改或删除动作。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { personnelPaging } from '#/api';

// 历史接口与作用域类型从统一人事入口推导。
type FieldsApi = PersonnelGroups['fields'];
type FieldScope = { companyKey: string; orgId?: number };
type HistoryQuery = Parameters<FieldsApi['FieldHistory']>[0];
export type FieldHistoryPage = PersonnelResult<FieldsApi['FieldHistory']>;
type FieldRecord = NonNullable<FieldHistoryPage['items']>[number];
type FieldDifference = NonNullable<FieldRecord['differences']>[number];

// 页面允许的查询条件，编号保持数值字段原样。
export interface FieldHistoryFilters {
  after?: string; // 改后状态
  before?: string; // 原状态
  duty?: string; // 职责
  field?: string; // 资料类别
  from?: string; // 开始日期，按公司所在地
  memberId?: number; // 修改人
  reason?: string; // 修改原因
  until?: string; // 结束日期，按公司所在地
}

// 每页固定二十条，未填条件不进入查询对象。
export function makeHistoryQuery(
  scope: FieldScope,
  filters: FieldHistoryFilters,
  page: number,
): HistoryQuery {
  return {
    scope: { ...scope, catalogOnly: undefined },
    ...filters,
    ...personnelPaging({ page, pageSize: 20 }),
  };
}

// 一条记录的多个格子差异逐行返回，定位信息随每行保留。
export function flattenFieldHistory(page: FieldHistoryPage) {
  return (page.items ?? []).flatMap((record) =>
    (record.differences ?? []).map((difference) => ({
      record,
      ...record,
      ...difference,
    })),
  );
}

// 展示行类型不包含任何操作入口。
export type FieldHistoryRow = {
  record: FieldRecord;
} & FieldDifference;
