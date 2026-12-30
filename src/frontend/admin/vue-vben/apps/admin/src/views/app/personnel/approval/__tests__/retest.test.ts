// 只使用固定版响应格式。错误信息不得混入内部说明或非本单资料。
import { expect, it, vi } from 'vitest';

import zh from '#/locales/langs/zh-CN/personnelDesk.json';

import { approvalConflict } from '../conflict';
import { displayComparison } from '../labels';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: { days: string }) =>
    String(Reflect.get(zh, key.split('.')[1] ?? '')).replace(
      '{days}',
      values?.days ?? '',
    ),
}));

// 仅翻译证件类型，证件号码按原文。
it('补证审批和护照前后对照显示业务名称', () => {
  expect(displayComparison('documentType', 'CN_ID')).toBe('居民身份证');
  expect(displayComparison('documentType', 'PASSPORT')).toBe(zh.PASSPORT);
  expect(displayComparison('documentType', 'OTHER_CODE')).toBe('');
  expect(displayComparison('documentNo', '000098')).toBe('000098');
});

// 原始原因和未知文案一律不直接插入。
it('编制不足仅显示明确列出的缺额日，不能带出异常原文', () => {
  const reason = 'PER_ENTRY_CAPACITY';
  const message = '入职编制不足：2027-01-01、2027-01-03';
  const text = approvalConflict({ code: 409, reason, message });
  expect(text).toContain('2027-01-01、2027-01-03');
  expect(text).not.toContain('2027-01-02');
  expect(
    approvalConflict({ code: 409, reason, message: `${message}内部信息` }),
  ).not.toContain('内部信息');
  expect(
    approvalConflict({ code: 409, reason: 'PER_CONFLICT', message }),
  ).toBeUndefined();
});

// 竞争冲突和业务前置分别提示。
it('同名未核、跨日恢复及名单分组部分受理分别提示', () => {
  expect(approvalConflict({ code: 409, reason: 'PER_EXIT_RECHECK' })).toContain(
    '补核',
  );
  expect(approvalConflict({ code: 409, reason: 'PER_NAME_RECHECK' })).toContain(
    '同名',
  );
  expect(approvalConflict({ code: 409 }, 'OPENING')).toContain('已受理');
  expect(
    approvalConflict({ code: 403, reason: 'PER_NAME_RECHECK' }),
  ).toBeUndefined();
});
