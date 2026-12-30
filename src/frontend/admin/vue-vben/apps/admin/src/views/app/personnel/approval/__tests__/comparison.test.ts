// 核验结果不能带出银行卡内容，编制数量零不能丢。
import { expect, it } from 'vitest';

import {
  applicationReason,
  employeeFields,
  entryChecks,
  postFields,
} from '../comparison';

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

// 入职和异动共用对照依据。其他字段不能进入免占说明。
it('免占原因按原服务端字段呈现，日期和试用期不相互覆盖', async () => {
  const { changes, entryChecks, exemption } = await import('../comparison');
  const after = {
    date: '2030-01-07',
    probationEnd: '2030-03-06',
    exemptReason: '劳务按次',
    bank: '私有',
  };
  const before = { date: '2030-01-06', probationEnd: '2030-03-05' };
  expect(changes({ before, after }).map((x) => x.key)).toEqual([
    'date',
    'probationEnd',
    'exemptReason',
  ]);
  expect(exemption({ after }, '旧依据')).toBe('劳务按次');
  expect(exemption({}, '原单')).toBe('原单');
  expect(entryChecks({ after })).not.toHaveProperty('bank');
});

// 接收门店在有权时显示工号和日期，缺失时不得用其他编号补位。
it('获权工号和生效日原文不截断，无权工号不显示', () => {
  for (const staffNo of ['000012', '9007199254740999']) {
    const date = '2027-01-31';
    expect(employeeFields({ staffNo, date })).toMatchObject({
      staffNo,
      effectiveOn: date,
    });
  }
  expect(employeeFields({})).toHaveProperty('staffNo', undefined);
});
