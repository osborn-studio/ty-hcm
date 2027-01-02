// 没有权限的那一块不发请求，读多少说多少。
import { beforeEach, expect, it, vi } from 'vitest';

import { readBlock, readTodayCount, todayKeys } from '../source';

const api = vi.hoisted(() => ({
  desk: vi.fn(),
  entry: vi.fn(),
  move: vi.fn(),
  exit: vi.fn(),
  daily: vi.fn(),
}));
vi.mock('#/api', async (source) => ({
  ...(await source<object>()),
  fetchPersonnel: () => ({
    approval: { PersonnelApprovalDesk: api.desk },
    entry: { ListPersonnelEntries: api.entry },
    move: { ListPersonnelMoves: api.move },
    exit: { ListPersonnelExits: api.exit },
    roster: { ListDaily: api.daily },
  }),
}));

const none = { items: [], total: '0', counts: {} };
// 每条用例重新给空回复。
beforeEach(() => {
  vi.resetAllMocks();
  api.desk.mockResolvedValue({ ...none, zone: 'Asia/Shanghai' });
  for (const read of [api.entry, api.move, api.exit])
    read.mockResolvedValue(none);
});

it('后端没有下发的页面不读', () => {
  const given = new Set(['PersonnelExit', 'PersonnelPending']);
  expect(todayKeys((name) => given.has(name))).toEqual(['desk', 'exit']);
});

it('能处理卡住单据且真有卡住的，才再读一次', async () => {
  await readBlock('desk');
  expect(api.desk).toHaveBeenCalledTimes(1);
  // 有件数但没有处置资格，也不读。
  api.desk.mockResolvedValue({ ...none, blocked: '2' });
  await readBlock('desk');
  expect(api.desk).toHaveBeenCalledTimes(2);
  api.desk.mockResolvedValue({
    ...none,
    blocked: '1',
    canResolveBlocked: true,
    items: [{ caseId: '16', requiredAction: '处理受阻单据' }],
    total: '1',
  });
  await readBlock('desk');
  expect(api.desk.mock.calls.slice(2).map(([q]) => q.tab)).toEqual([
    'pending',
    'blocked',
  ]);
});

it('一页装不下时按在办的页签再读，仍装不下就说还差几件', async () => {
  const rows = Array.from({ length: 100 }, (_, i) => ({
    caseId: `${i}`,
    tab: '已入职',
  }));
  const counts = { 全部: '250', 已入职: '140', 等员工: '110', 审批中: '0' };
  api.entry
    .mockResolvedValueOnce({ items: rows, total: '250', counts })
    .mockResolvedValueOnce({
      items: Array.from({ length: 100 }, (_, i) => ({
        caseId: `w${i}`,
        tab: '等员工',
      })),
      total: '110',
      counts,
    });
  const found = await readBlock('entry');
  expect(api.entry.mock.calls.map(([q]) => q.tab)).toEqual([
    undefined,
    '等员工',
  ]);
  expect(found.rest).toBe(10);
});

it('人数分两次读，只取总数', async () => {
  api.daily.mockImplementation(({ tab }) => ({
    total: tab === 'ACTIVE' ? 5 : 1,
  }));
  const found = await readBlock('people');
  expect(found.people).toEqual({ active: 5, pending: 1 });
  expect(api.daily.mock.calls.map(([q]) => [q.tab, q.size])).toEqual([
    ['ACTIVE', 1],
    ['PENDING', 1],
  ]);
});

it('总数给别处用：只算等我的，有一块没读到就说不全', async () => {
  api.desk.mockResolvedValue({
    ...none,
    zone: 'Asia/Shanghai',
    items: [{ caseId: '18', requiredAction: '审批' }],
    total: '1',
  });
  api.entry.mockResolvedValue({
    items: [
      { caseId: '18', tab: '审批中', actions: ['VIEW'] },
      { caseId: '14', tab: '等 HR 核验', actions: ['VERIFY'] },
      { caseId: '13', tab: '等员工', actions: ['VIEW'] },
    ],
    total: '3',
  });
  const given = new Set(['PersonnelEntry', 'PersonnelPending']);
  const has = (name: string) => given.has(name);
  expect(await readTodayCount(has)).toEqual({ complete: true, count: 2 });
  api.entry.mockRejectedValue(new Error('offline'));
  expect(await readTodayCount(has)).toEqual({ complete: false, count: 1 });
  expect(api.move).not.toHaveBeenCalled();
});
