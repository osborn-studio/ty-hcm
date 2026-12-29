// 修改记录查询保留文本总数，并将每次修改展开为只读明细。
import { expect, it } from 'vitest';

import { flattenFieldHistory, makeHistoryQuery } from '../field-history';

// 筛选字段与接口一一对应，分页固定从 1 开始。
it('按哪里、职责、资料、修改人、时间和原因查询', () => {
  const result = makeHistoryQuery(
    { companyKey: 'company', orgId: 8 },
    {
      duty: 'operator',
      field: 'name',
      memberId: 7,
      before: 'read',
      after: 'write',
      reason: '核对需要',
      from: '2026-12-01',
      until: '2026-12-28',
    },
    2,
  );
  expect(result).toEqual({
    scope: { companyKey: 'company', orgId: 8, catalogOnly: undefined },
    duty: 'operator',
    field: 'name',
    memberId: 7,
    before: 'read',
    after: 'write',
    reason: '核对需要',
    from: '2026-12-01',
    until: '2026-12-28',
    page: 2,
    pageSize: 20,
  });
});

// 同一次多格修改逐行展示，记录本身没有变更入口。
it('展开前后差异并保留原始总数和记录定位', () => {
  const page = {
    total: '9223372036854775807',
    items: [
      {
        commandId: 'command',
        changedAt: '2026-12-28T10:00:00+08:00',
        memberId: 7,
        memberName: '合成负责人',
        reason: '核对需要',
        mode: 'INDEPENDENT',
        companyVersion: '1',
        storeVersion: '2',
        affected: [8],
        differences: [
          { duty: 'operator', field: 'name', before: 'read', after: 'write' },
          { duty: 'operator', field: 'phone', before: 'none', after: 'read' },
        ],
      },
    ],
  };
  const rows = flattenFieldHistory(page);
  expect(rows).toHaveLength(2);
  expect(rows[0]).toMatchObject({
    commandId: 'command',
    memberId: 7,
    memberName: '合成负责人',
    reason: '核对需要',
    field: 'name',
    before: 'read',
    after: 'write',
  });
  expect(page.total).toBe('9223372036854775807');
  expect(Object.keys(rows[0] ?? {})).not.toContain('actions');
});
