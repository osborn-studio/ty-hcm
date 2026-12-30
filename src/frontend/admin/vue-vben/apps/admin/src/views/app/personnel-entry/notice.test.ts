// 办理提示须给出下一步，不根据不足两位猜测人数或锁定日。
import { expect, it } from 'vitest';

import verify from '../../../locales/langs/zh-CN/personnel-verify.json';
import arrival from '../../../locales/langs/zh-CN/personnelArrival.json';
import owners from '../../../locales/langs/zh-CN/personnelFields.json';

it('无审批人引导核查资料权限', () =>
  expect(verify.noApprover).toContain('资料权限'));
it('零人和一人均提示补足负责人', () =>
  expect(owners.stewards.needsBackup).toContain('不足两位'));
it('期间中间某日锁定不指称实际到岗日锁定', () => {
  for (const text of [arrival.locked, arrival.lockedPreview])
    expect(text).toContain('期间');
});
