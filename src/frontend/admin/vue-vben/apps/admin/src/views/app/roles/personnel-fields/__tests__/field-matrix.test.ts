// 资料矩阵联动只修改目标单元格，保留服务端返回的其他职责和资料。
import { describe, expect, it } from 'vitest';

import { countFieldChanges, setFieldCell } from '../field-matrix';

// 合成矩阵不包含任何员工资料。
const matrix = [
  { duty: 'operator', cells: { name: 'read', phone: 'none' } },
  { duty: 'approver', cells: { name: 'read', phone: 'read' } },
];

describe('资料看改联动', () => {
  it('勾改同时勾看，取消看同时取消改', () => {
    const writable = setFieldCell(matrix, 'operator', 'phone', 'write');
    expect(writable[0]?.cells?.phone).toBe('write');
    expect(writable[1]?.cells?.phone).toBe('read');

    const readable = setFieldCell(writable, 'operator', 'phone', 'read');
    expect(readable[0]?.cells?.phone).toBe('read');
    const hidden = setFieldCell(readable, 'operator', 'phone', 'none');
    expect(hidden[0]?.cells?.phone).toBe('none');
  });

  it('取消改保留看，原矩阵和其他单元格不被改写', () => {
    const writable = setFieldCell(matrix, 'operator', 'name', 'write');
    const readable = setFieldCell(writable, 'operator', 'name', 'read');
    expect(readable[0]?.cells).toEqual({ name: 'read', phone: 'none' });
    expect(matrix[0]?.cells).toEqual({ name: 'read', phone: 'none' });
    expect(readable[1]).toBe(matrix[1]);
  });

  it('改动数量按实际不同的单元格计算', () => {
    const writable = setFieldCell(matrix, 'operator', 'phone', 'write');
    const changed = setFieldCell(writable, 'approver', 'name', 'none');
    expect(countFieldChanges(matrix, changed)).toBe(2);
    expect(countFieldChanges(matrix, matrix)).toBe(0);
  });
});
