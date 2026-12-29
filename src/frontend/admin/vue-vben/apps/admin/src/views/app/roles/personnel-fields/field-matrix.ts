// 资料权限矩阵只保存服务端定义的看、改状态，不持有员工资料。
import type { PersonnelGroups, PersonnelResult } from '#/api';

// 七项资料权限接口的生成响应类型统一从人事入口推导。
export type FieldPreview = PersonnelResult<
  PersonnelGroups['fields']['ReadFieldMatrix']
>;
export type FieldColumn = NonNullable<FieldPreview['data']>[number];
export type FieldDifference = NonNullable<FieldPreview['differences']>[number];
export type FieldCell = 'none' | 'read' | 'write';

// 写入态同时包含查看态，取消查看必须归为不显示。
export function setFieldCell(
  columns: FieldColumn[],
  duty: string,
  field: string,
  value: FieldCell,
): FieldColumn[] {
  return columns.map((column) => {
    // 非目标职责保留原对象，避免草稿之间交叉修改。
    if (column.duty !== duty) return column;
    const cells = { ...column.cells, [field]: value };
    return { ...column, cells };
  });
}

// 按职责和资料逐项比较，保存按钮只统计真实差异。
export function countFieldChanges(before: FieldColumn[], after: FieldColumn[]) {
  let count = 0;
  for (const column of after) {
    // 每个职责只与同职责原值比较。
    const original = before.find((row) => row.duty === column.duty)?.cells;
    for (const [field, value] of Object.entries(column.cells ?? {})) {
      if (original?.[field] !== value) count++;
    }
  }
  return count;
}
