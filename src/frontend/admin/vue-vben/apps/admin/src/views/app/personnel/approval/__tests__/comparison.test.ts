// 核验结果不能带出银行卡内容，编制数量零不能丢。
import { expect, it } from 'vitest';

import { entryChecks, postFields } from '../comparison';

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
