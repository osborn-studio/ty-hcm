// 办理提示须给出下一步，不根据不足两位猜测人数或锁定日。
import { expect, it } from 'vitest';

import verify from '../../../locales/langs/zh-CN/personnel-verify.json';
import arrival from '../../../locales/langs/zh-CN/personnelArrival.json';
import owners from '../../../locales/langs/zh-CN/personnelFields.json';

it('无审批人引导核查资料权限', () =>
  expect(verify.noApprover).toContain('资料权限'));
it('零人和一人均提示补足负责人', () =>
  expect(owners.stewards.needsBackup).toContain('不足两位'));
it('实际日期被锁和期间中间某日被锁分开说明', () => {
  for (const text of [arrival.lockedSpan, arrival.lockedSpanPreview]) {
    expect(text).toContain('改期涉及的期间被锁');
    expect(text).not.toContain('实际');
  }
  expect(arrival.lockedDay).toContain('实际日期被锁');
  expect(arrival.lockedDayPreview).toContain('实际到岗日被锁');
  // 当场查验还不知道锁的是哪一天，只说因锁定没送审。
  expect(arrival.locked).toContain('因日期锁定，改期未送审');
  expect(arrival.locked).not.toContain('实际');
});
