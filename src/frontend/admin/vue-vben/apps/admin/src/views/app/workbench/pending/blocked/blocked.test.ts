// 受阻页签、单据路由和列可见性。
import { expect, it } from 'vitest';

import { commands, deskQuery } from '../../../personnel/approval/desk';
import { columnsFor, panelFor } from '../../../personnel/approval/registry';
import { duration, tabsFor } from './list';

// 受权空页和无权必须有区别，拒绝优先于旧计数。
it('仅我的待办按处置授权显示页签', () => {
  expect(tabsFor('mine', { blocked: '3' })).toEqual([]);
  expect(tabsFor('pending', {})).toEqual([]);
  expect(
    tabsFor('pending', { canResolveBlocked: false, blocked: '5' }),
  ).toEqual([]);
  expect(tabsFor('pending', { canResolveBlocked: true, pending: '7' })).toEqual(
    [
      { key: 'pending', count: '7' },
      { key: 'blocked', count: '0' },
    ],
  );
});

// 寻找单据时保留工号文字与快照。
it('单独查询受阻单据，不混入审批操作', () => {
  const row = { kind: 'ENTRY', actions: ['APPROVE'], title: '员工入职' };
  expect(
    deskQuery(
      'blocked',
      { keyword: ' 0007 ' },
      { page: 2, pageSize: 20 },
      '甲',
    ),
  ).toMatchObject({
    tab: 'blocked',
    keyword: '0007',
    snapshot: '甲',
  });
  expect(panelFor('blocked', row)).toMatchObject({
    key: 'BLOCKED',
    review: true,
  });
  expect(commands('blocked', row, true)).toEqual([]);
});

// 处置表不显示没有获得的员工信息。
it('按图29的顺序显示有权列', () => {
  const row = {
    title: '员工入职',
    staffNo: '0008',
    content: '待入职',
    blockedStep: '审批',
    blockedReason: '当前没人能审批',
    blockedSince: '2026-12-20T00:00:00Z',
    submitter: '合成甲',
  };
  expect(columnsFor('blocked', [row])).toEqual([
    'title',
    'staffNo',
    'content',
    'blockedStep',
    'blockedReason',
    'blockedSince',
    'submitter',
    'actions',
  ]);
});

// 时长取实际经过的时间，不用浏览器日历日。
it('跨时区按经过时间显示卡了多久', () => {
  const now = Date.parse('2026-12-21T05:00:00Z');
  expect(duration('2026-12-21T10:00:00+08:00', now)).toEqual(['hours', 3]);
  expect(duration('2026-12-19T04:00:00Z', now)).toEqual(['days', 2]);
  expect(duration('2026-12-21T04:55:00Z', now)).toEqual(['minutes', 5]);
  expect(duration(undefined, now)).toBeUndefined();
});
