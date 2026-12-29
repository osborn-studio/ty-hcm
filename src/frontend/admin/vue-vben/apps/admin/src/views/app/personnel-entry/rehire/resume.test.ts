// 经办原号查证不允许把在办、已退回的原号当作核准证明。
import { expect, it } from 'vitest';

import { priorIssue } from './rehire';
import { approvedIssue, formerPeriod, originalRequest } from './resume';

// 旧号核对只回填已填写字段，未填项不写默认值，也不生成新请求号。
it('核准和退补均原样使用原安排，金额、登记号和布尔值无损', () => {
  const issue = {
    registration: '0009',
    requestId: '原申请',
    confirmed: true,
    mode: 'SELF',
    login: 'synthetic',
    name: '合成乙',
    terms: {
      company: '甲',
      store: '0002',
      amount: '6000.00',
      noProbation: false,
    },
  };
  const request = originalRequest(issue);
  // 按出站 JSON 比较，避免把未填写的字段发送为空串或默认值。
  const body = JSON.stringify(request);
  expect(JSON.parse(body)).toStrictEqual(issue);
  expect(request.draft).toBeUndefined();
  expect(request.terms?.exemptReason).toBeUndefined();
});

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
