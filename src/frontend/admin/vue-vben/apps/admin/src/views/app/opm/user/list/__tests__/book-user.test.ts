// 选账模式的账号岗位与任职记录分开，可撤销草稿不会改写原成员关系。
import { describe, expect, it } from 'vitest';

import { bookUserChange, change } from '../../../../directory/model';
import {
  bookPositions,
  selectPositions,
  validNotes,
  validPrimary,
} from '../user-fields';

const choices = [
  { id: 11, name: '接待', orgUnitId: 1, status: 'ON' },
  { id: 12, name: '排班', orgUnitId: 1, status: 'ON' },
  { id: 13, name: '质检', orgUnitId: 2, status: 'ON' },
  { id: 14, name: '旧岗', orgUnitId: 1, status: 'OFF' },
];
const user = {
  id: 7,
  version: '41',
  orgUnitIds: [1, 2],
  positionIds: [11, 12, 13],
  primaryPositionId: 11,
  roleIds: [5],
  description: '原备注',
};

describe('选账用户关系', () => {
  it('备注按 UTF-8 字节长度和后端限制对齐', () => {
    expect(validNotes('人'.repeat(341))).toBe(true);
    expect(validNotes(`${'人'.repeat(341)}A`)).toBe(false);
    expect(validNotes()).toBe(true);
  });

  it('多个已选岗位只允许指定其中一个主岗，其余均为兼岗', () => {
    expect(validPrimary(user)).toBe(true);
    expect(validPrimary({ ...user, primaryPositionId: 0 })).toBe(false);
    expect(validPrimary({ ...user, primaryPositionId: 99 })).toBe(false);
    expect(validPrimary({ positionIds: [] })).toBe(true);
    expect(validPrimary({ positionIds: [], primaryPositionId: 12 })).toBe(
      false,
    );
    const result = bookPositions(choices, user);
    expect(result.primary.map((row) => row.value)).toEqual([11, 12, 13]);
    expect(result.secondary).toEqual(['排班', '质检']);
  });

  it('选项只显示所选组织的有效岗位，失配旧岗待明确处理，不能暗中删除', () => {
    const next = { ...user, orgUnitIds: [1] };
    const result = bookPositions(choices, next);
    expect(result.options.map((row) => row.value)).toEqual([11, 12]);
    expect(result.primary.map((row) => row.value)).toEqual([11, 12]);
    expect(result.outside).toEqual(['质检']);
    expect(next.positionIds).toEqual([11, 12, 13]);
    expect(bookPositions(choices, { ...user, orgUnitIds: [] }).options).toEqual(
      [],
    );
  });

  it('移除主岗后要求重新指定，清空岗位时显式撤下主岗，旧草稿不变', () => {
    const next = selectPositions(user, [12, 13]);
    expect(next.primaryPositionId).toBe(0);
    expect(validPrimary(next)).toBe(false);
    expect(selectPositions(user, [11, 13]).primaryPositionId).toBe(11);
    const empty = selectPositions(user, []);
    expect(validPrimary(empty)).toBe(true);
    expect(bookUserChange(user, empty, 'q')?.data).toEqual({
      positionIds: [],
      primaryPositionId: 0,
    });
    expect(user.primaryPositionId).toBe(11);
  });

  it('只换主岗或清空备注时只提交对应字段，旧目录继续忽略两个新字段', () => {
    const next = { ...user, primaryPositionId: 13, description: '' };
    const update = bookUserChange(user, next, 'q');
    expect(update?.data).toEqual({ primaryPositionId: 13, description: '' });
    expect(update?.updateMask?.toSorted()).toEqual([
      'description',
      'primaryPositionId',
    ]);
    expect(update?.expectedVersion).toBe('41');
    expect(change('user', user, next, 'q')).toBeUndefined();
    expect(bookUserChange(user, user, 'q')).toBeUndefined();
  });

  it('新增允许无岗位，选择岗位后同时提交主岗及备注', () => {
    expect(bookUserChange({}, { username: 'first' }, 'n')?.data).toEqual({
      username: 'first',
    });
    const row = {
      username: 'second',
      description: '仅本店',
      orgUnitIds: [1],
      positionIds: [11],
      primaryPositionId: 11,
    };
    expect(bookUserChange({}, row, 'n')?.data).toEqual(row);
  });
});
