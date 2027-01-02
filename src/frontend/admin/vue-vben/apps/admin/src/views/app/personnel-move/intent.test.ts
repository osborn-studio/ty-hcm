// 九类异动按实际业务分开组装，切换类型不携带前一份输入。
import type { Draft } from './intent';

import { expect, it } from 'vitest';

import { build, validate } from './intent';

// 合成的当前工作、岗位及授权。
const employee = {
  actions: [
    'regularize',
    'transfer',
    'promote',
    'pay_change',
    'secondment',
    'relation_change',
  ],
  actionObjects: {
    regularize: 'a',
    transfer: 'a',
    promote: 'a',
    pay_change: 'a',
    secondment: 'a',
    relation_change: 'a',
  },
  employmentVersion: '9007199254740993',
  employmentNo: '0009',
  fields: {
    company: 'c',
    store: '1',
    payGroup: 'g',
    relation: 'LABOR',
    status: 'PROBATION',
  },
  masked: { salary: '' },
  salaryUnit: 'HOUR',
  currency: 'CNY',
  posts: [
    { kind: 'PRIMARY', segmentNo: 'main' },
    { kind: 'PART_TIME', segmentNo: 'part', lastDay: '2027-02-01' },
  ],
};
// 调店目标与工资组都来自可选列表。
const draft: Draft = {
  employee,
  kind: 'TRANSFER',
  day: '2027-01-01',
  today: '2026-12-27',
  reason: ' 调配 ',
  company: 'c2',
  store: '2',
  targetObjectId: 'b',
  post: { position: 'p', department: '7', canExempt: true },
  group: { group: 'g2', unit: 'MONTH', currency: 'CNY', policyKey: 'pr' },
  amount: '2000.50',
  occupy: true,
};

// 转正和工资不夹带岗位。
it('转正使用工作版本，调薪只加新金额', () => {
  const move = build({ ...draft, kind: 'PROBATION' }).move;
  expect(move).toEqual({
    kind: 'PROBATION',
    employmentNo: '0009',
    expectedVersion: '9007199254740993',
    objectId: 'a',
    reason: '调配',
    effectiveOn: '2027-01-01',
  });
  expect(build({ ...draft, kind: 'PAY' }).move).toEqual({
    ...move,
    kind: 'PAY',
    amount: '2000.50',
  });
});

// 晋升换岗沿用现公司、门店及组。
it('跨公司调动与晋升按选岗提交，免占必须是获准劳务并说明原因', () => {
  expect(build(draft).move).toMatchObject({
    kind: 'TRANSFER',
    amount: '2000.50',
    payPolicyKey: 'pr',
    target: {
      objectId: 'b',
      company: 'c2',
      transferType: 'CROSS_COMPANY',
      position: 'p',
      departmentId: '7',
      occupy: true,
      payGroup: 'g2',
    },
  });
});
// 晋升时沿用原公司和工资组。
it('晋升换岗仍在原公司', () => {
  const promotion = {
    ...draft,
    kind: 'GRADE' as const,
    company: 'c',
    store: '1',
  };
  expect(build(draft).move).not.toHaveProperty('promotion');
  expect(build(promotion).move).toMatchObject({
    promotion: true,
    kind: 'TRANSFER',
    target: {
      company: 'c',
      payGroup: 'g',
      transferType: 'INTERNAL',
      occupy: true,
    },
  });
});
// 按选定岗位或实际免占原因约束。
it('免占必须是获准劳务并说明原因', () => {
  expect(validate({ ...draft, occupy: false })).toBe('exemption');
  expect(
    validate({
      ...draft,
      occupy: false,
      exemptReason: '劳务',
      post: { ...draft.post, canExempt: false },
    }),
  ).toBe('exemption');
});

// 临时支援不占编制，新增兼岗可持续。
it('支援保留派出岗且不新增占用', () => {
  const lastDay = '2027-02-01';
  const assignment = build({
    ...draft,
    kind: 'SECONDMENT',
    lastDay,
  }).assignment;
  expect(assignment).toMatchObject({
    kind: 'SECONDMENT',
    parentSegment: 'main',
    lastDay,
  });
  expect(assignment).not.toHaveProperty('occupy');
});

// 新增兼岗不传计量，保留自选末日。
it('兼岗允许空止日或明确末日，由服务端计量', () => {
  const lastDay = '2027-02-01';
  expect(
    build({ ...draft, kind: 'PART_TIME' }).assignment?.lastDay,
  ).toBeUndefined();
  const part = build({ ...draft, kind: 'PART_TIME', lastDay }).assignment;
  expect(part).toMatchObject({
    effectiveOn: draft.day,
    lastDay,
    occupy: true,
    departmentId: '7',
    positionKey: 'p',
  });
  expect(part).not.toHaveProperty('fte');
});

// 两种提前结束用相同的末日意图。
it.each(['END_PART', 'END_SUPPORT'] as const)(
  '结束办理只传原岗和最后一天 %s',
  (kind) => {
    const segmentNo = 'part';
    const type = kind === 'END_PART' ? 'PART_TIME' : 'SECONDMENT';
    const posts = [{ kind: type, segmentNo, lastDay: '2027-02-01' }];
    expect(
      build({ ...draft, employee: { ...employee, posts }, kind, segmentNo })
        .assignmentEnd,
    ).toEqual({
      employmentNo: '0009',
      objectId: 'a',
      expectedVersion: '9007199254740993',
      reason: '调配',
      segmentNo,
      lastDay: draft.day,
    });
  },
);

// 转全职逐岗占用，沿用试用安排。
it('变更用工类型不另设试用期，不得免占全职编制', () => {
  const full = { ...draft, kind: 'RELATION' as const, relation: 'FULL_TIME' };
  expect(build(full).relation).toMatchObject({
    relation: 'FULL_TIME',
    occupy: true,
    payGroup: 'g2',
    amount: '2000.50',
  });
  expect(build(full).relation).not.toHaveProperty('probationEnd');
  expect(validate({ ...full, exemptSegments: ['part'] })).toBe('exemption');
});

// 不以备注版本、门店名称或行键代替授权定位。
it('缺少原工作版本或目标对象时拒绝发送', () => {
  expect(
    validate({
      ...draft,
      employee: { ...employee, employmentVersion: undefined },
    }),
  ).toBe('invalid');
  expect(validate({ ...draft, targetObjectId: undefined })).toBe('invalid');
});

// 原组不变时，不写任何工资变更字段。
it('用工类型变更保留原工资组时不复制原金额和政策', () => {
  const group = {
    group: 'g',
    unit: 'HOUR',
    currency: 'CNY',
    policyKey: 'ignore',
  };
  const result = build({
    ...draft,
    group,
    kind: 'RELATION',
    relation: 'FULL_TIME',
  }).relation;
  expect(result).not.toHaveProperty('payGroup');
  expect(result).not.toHaveProperty('amount');
  expect(result).not.toHaveProperty('payPolicyKey');
});

// 换组同口径时只带新组及其政策。
it('用工类型变更换组但单位币种不变时沿用金额', () => {
  const group = {
    group: 'g3',
    unit: 'HOUR',
    currency: 'CNY',
    policyKey: 'new',
  };
  const result = build({
    ...draft,
    group,
    kind: 'RELATION',
    relation: 'FULL_TIME',
  }).relation;
  expect(result).toMatchObject({ payGroup: 'g3', payPolicyKey: 'new' });
  expect(result).not.toHaveProperty('amount');
});

// 原公司原工资组内调岗只换岗位，不能把原工资政策当成换组申请。
it('同公司不换组的调岗只在目标里保留原工资组', () => {
  const same = {
    ...draft,
    company: 'c',
    store: '1',
    targetObjectId: 'a',
    group: { group: 'g', currency: 'CNY', unit: 'HOUR', policyKey: 'original' },
  };
  const move = build(same).move;
  expect(move?.target?.payGroup).toBe('g');
  expect(move).not.toHaveProperty('payPolicyKey');
  expect(move).not.toHaveProperty('amount');
  // 换雇主时即使组名相同仍使用接收公司的核准组合。
  expect(build({ ...same, company: 'c2' }).move?.payPolicyKey).toBe('original');
});
