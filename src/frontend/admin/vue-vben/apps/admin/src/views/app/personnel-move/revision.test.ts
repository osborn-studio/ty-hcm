// 原单回读绑定当前代次，不能凭姓名、工号重搜后误改。
import { expect, it, vi } from 'vitest';

import { build } from './intent';
import { freshRow, readRevision, recover, resume, submitRow } from './revision';

const row = {
  caseId: '1',
  revisionId: '12',
  revisionNo: '2',
  version: '9',
  actions: ['EDIT', 'SUBMIT'],
};
const employee = {
  employmentNo: 'e',
  fields: { company: 'c', store: '1', payGroup: 'g' },
};

// 经办查询须带修订定位，未授权工资不发独立查询。
it('回填前以四项原单定位查稿，对照未获权时不取工资', async () => {
  const reply = {
    draft: { move: { employmentNo: 'e', kind: 'PAY' } },
    employee,
  };
  const read = vi.fn().mockResolvedValue(reply);
  const pay = vi.fn();
  const result = await readRevision(row, read, pay);
  expect(result.reply).toEqual(reply);
  expect(read).toHaveBeenCalledWith({
    caseId: '1',
    revisionId: '12',
    revisionNo: '2',
    expectedVersion: '9',
  });
  expect(pay).not.toHaveBeenCalled();
});

// 修订和创建的回执必须与本次保存吻合。
it('工作版本与原单版本独立，保存后按最新修订送审', () => {
  expect(
    submitRow({ ...row, generation: 3, state: 'DRAFT' }, row),
  ).toMatchObject({ generation: '3', version: '9', caseId: '1' });
  expect(() =>
    submitRow({ ...row, caseId: '2', generation: 3, state: 'DRAFT' }, row),
  ).toThrow();
  expect(() => submitRow({ state: 'PENDING' })).toThrow();
});

// 选择器先刷新目录，再从获准候选还原原选择。
function transferFixture() {
  const move = {
    employmentNo: 'e',
    effectiveOn: '2027-01-01',
    kind: 'TRANSFER',
    target: {
      company: 'next',
      objectId: 'b',
      departmentId: '7',
      position: 'p',
      payGroup: 'g2',
      occupy: true,
    },
    amount: '2010.20',
    reason: '变更',
  };
  const reply = { employee, day: '2026-12-29', draft: { move } };
  return { reply, move };
}
// 只能为同一员工还原目标岗位。
it('原调店稿还原目标公司门店和工资，拒绝其他员工的内容', () => {
  const { reply, move } = transferFixture();
  const data = resume(reply);
  expect(data).toMatchObject({
    kind: 'TRANSFER',
    day: move.effectiveOn,
    company: 'next',
    targetObjectId: 'b',
    reason: '变更',
    amount: '2010.20',
  });
  expect(
    recover(data, [{ department: '7', position: 'p' }], [{ group: 'g2' }]),
  ).toMatchObject({ post: { position: 'p' }, group: { group: 'g2' } });
  expect(recover(data, [], []).group).toBeUndefined();
  expect(() =>
    resume({ ...reply, employee: { employmentNo: 'other' } }),
  ).toThrow();
});

// 分清结束的岗位，原稿末日不能自动改为今天。
it('支援提前结束从原稿恢复选定末日', () => {
  const draft = {
    assignmentEnd: {
      employmentNo: 'e',
      lastDay: '2027-01-01',
      segmentNo: 's',
      reason: '结束',
    },
  };
  expect(
    resume({
      employee,
      day: '2027-01-02',
      draft,
      comparison: { kind: 'END_SUPPORT' },
    }),
  ).toMatchObject({ kind: 'END_SUPPORT', day: '2027-01-01', segmentNo: 's' });
});

// 冲突后只按原单号选择，不能拿相邻的员工记录更新。
it('只回读同一单据的最新版本，不以姓名匹配', async () => {
  const list = vi
    .fn()
    .mockResolvedValueOnce({
      items: [{ caseId: '2' }],
      total: '21',
      snapshot: 's',
    })
    .mockResolvedValueOnce({ items: [row], total: '21', snapshot: 's' });
  expect(await freshRow('1', list)).toEqual(row);
  expect(list.mock.calls[1]?.[0]).toMatchObject({
    page: 2,
    pageSize: 20,
    snapshot: 's',
  });
});

// 晋升及变更用工类型的简写字段应正确恢复。
it('晋升回填不变成调店，变更用工类型省略工资组时恢复原组', () => {
  const { reply, move } = transferFixture();
  const promotion = { ...move, promotion: true };
  expect(resume({ ...reply, draft: { move: promotion } }).kind).toBe('GRADE');
  const relation = {
    employmentNo: 'e',
    relation: 'FULL_TIME',
    effectiveOn: move.effectiveOn,
  };
  expect(resume({ ...reply, draft: { relation } })).toMatchObject({
    kind: 'RELATION',
    group: { group: 'g' },
  });
  // 未改组时原稿也可能返回空字符串，仍沿用原组。
  const draft = { relation: { ...relation, payGroup: '' } };
  expect(resume({ ...reply, draft }).group).toEqual({ group: 'g' });
});

// 独立查阅返回两侧金额，同一组工资资料用于回填。
const salary = {
  before: '018.50',
  after: '023.00',
  unit: 'HOUR',
  currency: 'CNY',
};

// 经办草稿只放办理内容，独立读取的金额才能用于恢复调薪。
it('经办回填从本次授权的工资对照读取，旧组与新金额分开', () => {
  const draft = {
    move: { employmentNo: 'e', kind: 'PAY', effectiveOn: '2027-01-03' },
  };
  const value = { employee, day: '2026-12-30', draft };
  const pay = salary;
  const form = resume({ ...value, comparison: { payComparison: true } }, pay);
  expect(form.amount).toBe('023.00');
  expect(form.employee).toMatchObject({
    salary: '018.50',
    salaryUnit: 'HOUR',
    currency: 'CNY',
  });
  expect(resume(value, pay).amount).toBeUndefined();
  expect(employee).not.toHaveProperty('salary');
});

// 改动工资口径也要从该单工资查阅结果恢复。
it('用工类型改为月薪后重新打开仍保留拟改金额', () => {
  const relation = { employmentNo: 'e', relation: 'FULL_TIME', payGroup: 'g2' };
  const value = {
    employee,
    day: '2026-12-30',
    draft: { relation },
    comparison: { payComparison: true },
  };
  const pay = { ...salary, after: '3980.00', afterUnit: 'MONTH' };
  const form = resume(value, pay);
  const group = { group: 'g2', unit: 'MONTH' };
  expect(recover(form, [], [group])).toMatchObject({
    group,
    amount: '3980.00',
  });
});

// 单岗免占的旧稿可省略岗位清单，免占说明始终来自原稿。
const labor = {
  employmentNo: 'e',
  relation: 'LABOR',
  effectiveOn: '2027-01-03',
  reason: '调整用工安排',
  payGroup: '月薪组',
  payPolicyKey: '约定月薪',
  occupy: false,
  exemptReason: '临时劳务安排',
};

// 仅取本次实际涉及的岗位，已经截止的兼岗不参与。
const worker = {
  ...employee,
  actions: ['relation_change', 'pay_change'],
  actionObjects: { relation_change: '本店' },
  employmentVersion: '9',
  fields: { ...employee.fields, relation: 'FULL_TIME' },
  posts: [
    { kind: 'PRIMARY', segmentNo: '0001' },
    { kind: 'PART_TIME', segmentNo: '0002', lastDay: '2027-01-02' },
  ],
};
const returned = {
  employee: worker,
  day: '2027-01-03',
  draft: { relation: labor },
  comparison: { payComparison: true },
};

// 修改退回稿时，计薪与编制选择不能相互覆盖。
it('单岗免占原稿重新保存仍带原免占说明、工资组、政策和新金额', () => {
  const form = resume(returned, { ...salary, after: '3890.50' });
  const group = {
    group: labor.payGroup,
    policyKey: labor.payPolicyKey,
    unit: 'MONTH',
    currency: 'CNY',
  };
  const restored = recover(form, [], [group]);
  expect(build({ ...form, ...restored }).relation).toMatchObject({
    ...labor,
    exemptSegments: ['0001'],
    amount: '3890.50',
  });
});

// 多岗缺少原选择时禁止擅自改为全部占用或全部免占。
it('无法唯一定位免占岗位须重核，明确指定时按原选择回填', () => {
  const posts = [...worker.posts, { kind: 'PART_TIME', segmentNo: '0003' }];
  const value = { ...returned, employee: { ...worker, posts } };
  expect(() => resume(value)).toThrow();
  const relation = { ...labor, exemptSegments: ['0003'] };
  expect(resume({ ...value, draft: { relation } })).toMatchObject({
    exemptSegments: ['0003'],
    exemptReason: labor.exemptReason,
  });
});
