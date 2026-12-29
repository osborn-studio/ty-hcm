// 原工作证明和登录处理与普通发起分开，不凭同名核对账号。
import { expect, it } from 'vitest';

import { accountAction } from './binding';

// 复用账号无需预先分配入职登记号，恢复与创建分别说明。
it('账号复用、恢复和新开都必须与本人原工作核实结果一致', () => {
  expect(accountAction({ state: 'EXISTING', binding: 'REUSE' })).toBe('reuse');
  expect(accountAction({ state: 'DISABLED', binding: 'REUSE' })).toBe(
    'restore',
  );
  expect(accountAction({ state: 'NONE', binding: 'CREATE' })).toBe('create');
  expect(accountAction({ state: 'NONE' })).toBeUndefined();
  expect(accountAction({ state: 'TAKEN', binding: 'REUSE' })).toBeUndefined();
  expect(
    accountAction({ state: 'DISABLED', binding: 'CREATE' }),
  ).toBeUndefined();
});
