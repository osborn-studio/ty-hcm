// 保存前的变化表：只列改过的项目，写名称不写编号。
import type { Row } from '../model';

import { expect, it } from 'vitest';

import { draftRows } from '../draft-rows';

const options = {
  org: [
    { id: 1, name: '一店' },
    { id: 2, name: '二店' },
  ],
  permission: [],
  position: [{ id: 9, name: '店长' }],
  role: [],
  user: [{ id: 7, realname: '李店长' }],
};
const t = (key: string) => key;
// 目录和词条固定，只换改前改后的资料。
const rows = (kind: 'position' | 'user', old: Row, row: Row) =>
  draftRows({ kind, old, row }, { options, t });

it('没改就没有变化，改了逐项写现在和之后', () => {
  const old = { id: 5, name: '店长', headcount: 1, orgUnitId: 1, status: 'ON' };
  expect(rows('position', old, { ...old })).toEqual([]);
  const next = { ...old, headcount: 2, orgUnitId: 2, status: 'OFF' };
  expect(rows('position', old, next)).toEqual([
    { key: 'status', label: 'status', before: 'on', after: 'off' },
    { key: 'headcount', label: 'headcount', before: '1', after: '2' },
    { key: 'orgUnitId', label: 'orgUnitId', before: '一店', after: '二店' },
  ]);
});

it('多选写名字，顺序不同不算改，看不到的说明不在查看范围', () => {
  const old = { id: 5, orgUnitIds: [1, 2], positionIds: [] as number[] };
  const same = { ...old, orgUnitIds: [2, 1] };
  expect(rows('user', old, same)).toEqual([]);
  const next = { ...old, orgUnitIds: [99, 1, 98], positionIds: [9, 97] };
  expect(rows('user', old, next)).toEqual([
    {
      key: 'orgUnitIds',
      label: 'orgUnitIds',
      before: '一店、二店',
      after: '一店、outside',
    },
    {
      key: 'positionIds',
      label: 'positionIds',
      before: '',
      after: '店长、outsidePost',
    },
  ]);
});

it('角色读不到名字时仍写没有读到', () => {
  const old = { id: 5, roleIds: [] as number[] };
  expect(rows('user', old, { ...old, roleIds: [88] })).toEqual([
    { key: 'roleIds', label: 'roleIds', before: '', after: 'unread' },
  ]);
});
