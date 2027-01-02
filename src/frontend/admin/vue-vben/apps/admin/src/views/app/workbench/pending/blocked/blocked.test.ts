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
const visibleRow = {
  title: '员工入职',
  staffNo: '0008',
  content: '待入职',
  blockedStep: '审批',
  blockedReason: '当前没人能审批',
  blockedSince: '2026-12-20T00:00:00Z',
  submitter: '合成甲',
};
it('按图29的顺序显示有权列', () => {
  expect(columnsFor('blocked', [visibleRow])).toEqual([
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

// 外部列表只提供定位，先从普通待办重验处置资格。
it('链接带受阻页签和单据号时只打开授权页内的同一张单据', async () => {
  const { linkedDesk } = await import('./list');
  const read = async (tab: string) => ({
    canResolveBlocked: true,
    items: tab === 'blocked' ? [{ caseId: '0007' }, { caseId: '7' }] : [],
  });
  const data = await linkedDesk(
    'pending',
    { tab: 'blocked', caseId: '0007' },
    read,
  );
  expect(data.tab).toBe('blocked');
  expect(data.selected?.caseId).toBe('0007');
  const missing = await linkedDesk(
    'pending',
    { tab: 'blocked', caseId: '9' },
    read,
  );
  expect(missing.selected).toBeUndefined();
});

// 今日页点「去处理」只带单号，普通待办里有这张单就直接打开。
it('链接只带单号时打开普通待办里的同一张，别的页签不认', async () => {
  const { linkedDesk } = await import('./list');
  const read = async () => ({ items: [{ caseId: '0007' }] });
  const link = { caseId: '0007' };
  const data = await linkedDesk('pending', link, read);
  expect(data.selected?.caseId).toBe('0007');
  const mine = await linkedDesk('mine', link, read);
  expect(mine.selected).toBeUndefined();
  const other = await linkedDesk('pending', { caseId: '7' }, read);
  expect(other.selected).toBeUndefined();
});

// 无处置资格不发受阻请求，不能凭链接或旧计数展示入口。
it('无权的受阻链接静默回普通待办，不打开详情', async () => {
  const { linkedDesk } = await import('./list');
  const calls: string[] = [];
  const data = await linkedDesk(
    'pending',
    { tab: 'blocked', caseId: '8' },
    async (tab) => {
      calls.push(tab);
      return { blocked: '1', items: [{ caseId: '8' }] };
    },
  );
  expect(data.tab).toBe('pending');
  expect(data.selected).toBeUndefined();
  expect(tabsFor('pending', data)).toEqual([]);
  expect(calls).toEqual(['pending']);
});

// 接收确认仍限制为原来的四列，我发起的单据按获权受阻原因展示。
it('受阻原因不放宽接收步骤，也不丢失我发起的原单提示', async () => {
  const { deskPage } = await import('../../../personnel/approval/desk');
  const base = {
    blockedReason: '原审批人已离职',
    blockedStep: '审批',
    storeName: '原门店',
  };
  const data = await deskPage().read(async () => ({
    items: [
      { ...base, requiredAction: '确认接收' },
      { ...base, mine: true },
    ],
  }));
  expect(data.items[0]?.storeName).toBeUndefined();
  expect(data.items[1]?.waiting).toBe('原审批人已离职');
});

// 公用记录词典未覆盖的处置事件也必须有可读文案，不能把动作码交给页面。
it('终止审批和暂停等记录以本卡词条呈现，保留获准的意见', async () => {
  const { historyRow } = await import('./list');
  const row = {
    action: 'EXCEPTION_RETURN',
    actor: '合成甲',
    opinion: '无合格人',
    at: '2026-12-28T23:00:00Z',
  };
  expect(historyRow(row, 'Asia/Shanghai', () => '终止审批')).toEqual({
    at: '2026-12-29 07:00',
    actor: '合成甲',
    action: undefined,
    opinion: '终止审批 · 无合格人',
  });
  expect(historyRow({ action: 'SUBMIT' }, 'UTC', () => '')).toMatchObject({
    action: 'SUBMIT',
  });
});
