// 核验结果不能带出银行卡内容，编制数量零不能丢。
import { expect, it } from 'vitest';

import { applicationReason, entryChecks, postFields } from '../comparison';

// 原始值不应混入审批投影。
it('入职只列获准的附件结论和工号检查', () => {
  const fields = entryChecks({
    cardCheck: '000111',
    checks: { registration: '已核验', bank: '合成行' },
    numberCheck: '已预留工号名额',
  });
  expect(fields).toEqual({
    bankVerified: false,
    registration: '已核验',
    numberCheck: '已预留工号名额',
  });
});

// 区间和数量保持业务含义。
it('编制按岗保留零余额，隐藏内部定位', () => {
  const fields = postFields({
    segmentNo: '001',
    originalLast: '2026-12-01',
    proposedLast: '2026-12-08',
    available: 0,
    change: 'ADD',
  });
  expect(fields).toMatchObject({
    originalLast: '2026-12-01',
    proposedLast: '2026-12-08',
    available: 0,
    change: 'ADD',
  });
  expect(fields).not.toHaveProperty('segmentNo');
});

// 离职的枚举按辞典展示，其他业务的说明保持原文。
it('离职审批只翻译原申请的离职原因，保留异动和改期说明', () => {
  const translate = (key: string) => (key === 'PERSONAL' ? '个人原因' : '其他');
  expect(applicationReason({ kind: 'EXIT' }, 'PERSONAL', translate)).toBe(
    '个人原因',
  );
  expect(applicationReason({ title: '员工离职' }, 'PERSONAL', translate)).toBe(
    '个人原因',
  );
  expect(applicationReason({ kind: 'MOVE' }, '本人申请', translate)).toBe(
    '本人申请',
  );
  expect(applicationReason({ kind: 'EXIT_DATE' }, '日期有误', translate)).toBe(
    '日期有误',
  );
  expect(
    applicationReason({ kind: 'EXIT' }, undefined, translate),
  ).toBeUndefined();
});

// 关联改期、取消和更正使用发起人填写的说明，不按原离职枚举翻译。
it('离职关联单即使仍归员工离职也保留本次申请原因', () => {
  const row = { kind: 'EXIT', documentKind: 'CANCEL_EXIT' };
  expect(applicationReason(row, '本人决定留下', () => '其他')).toBe(
    '本人决定留下',
  );
});
