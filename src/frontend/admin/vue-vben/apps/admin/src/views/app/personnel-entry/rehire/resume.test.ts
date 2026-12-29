// 经办原号查证不允许把在办、已退回的原号当作核准证明。
import { expect, it } from 'vitest';

import { priorIssue } from './rehire';
import { approvedIssue, formerPeriod } from './resume';

// 请求号和安排都不重建。
it('只用核准的原文发单，退回或未明时不可重办', () => {
  const issue = priorIssue(
    { name: '合成甲', company: '甲', login: '合成账号' },
    '001',
  );
  expect(approvedIssue({ state: 'PASS', issue, registration: '001' })).toBe(
    issue,
  );
  expect(
    approvedIssue({ state: 'PASS', issue, registration: '002' }),
  ).toBeUndefined();
  expect(approvedIssue({ state: 'PENDING', issue })).toBeUndefined();
  expect(approvedIssue({ state: 'RETURNED', issue })).toBeUndefined();
});

// 不把首个失效日当最后工作日。
it('原工作结束日含当天，闰日后用下一日作为失效日，不能和本次重叠', () => {
  expect(formerPeriod('2024-02-01', '2024-02-29', '2024-03-01')).toEqual({
    from: '2024-02-01',
    until: '2024-03-01',
  });
  expect(
    formerPeriod('2024-02-01', '2024-02-29', '2024-02-29'),
  ).toBeUndefined();
});
