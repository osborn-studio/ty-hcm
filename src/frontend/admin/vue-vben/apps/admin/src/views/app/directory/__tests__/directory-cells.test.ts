// 清单里的组织和岗位换成名字，一个也看不到时说明原因，不说没有读到。
import { expect, it } from 'vitest';

import { cellText } from '../directory-cells';

const context = {
  options: {
    org: [{ id: 1, name: '一店' }],
    permission: [],
    position: [{ id: 10, name: '接待' }],
    role: [],
    user: [],
  },
  t: (key: string) => key,
  w: (key: string) => key,
};

it('看得到的写名字，看不到的不写编号', () => {
  const row = { orgUnitIds: [1, 9021], positionIds: [10] };
  expect(cellText(row, 'orgUnitIds', context)).toBe('一店');
  expect(cellText(row, 'positionIds', context)).toBe('接待');
});

it('一个也看不到时写不在查看范围，没有归属时写没有记录', () => {
  const row = { orgUnitIds: [9021], positionIds: [9031], roleIds: [88] };
  expect(cellText(row, 'orgUnitIds', context)).toBe('outside');
  expect(cellText(row, 'positionIds', context)).toBe('outsidePost');
  // 角色不按门店裁剪，没有名字就是没有读到。
  expect(cellText(row, 'roleIds', context)).toBe('unread');
  expect(cellText({}, 'orgUnitIds', context)).toBe('none');
});
