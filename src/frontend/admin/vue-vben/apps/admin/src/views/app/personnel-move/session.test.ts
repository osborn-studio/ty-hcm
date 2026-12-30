// 结果未知只查原单，已知失败复用本次操作请求号。
import { expect, it, vi } from 'vitest';

import { confirmation, operation, submission, verification } from './session';

// 复用真实命令处理，只替换界面入口。
vi.mock('#/api', async () => ({
  ...(await import('../../../api/composables/personnel-command')),
  ...(await import('../../../api/composables/personnel')),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 原单锁定期间不得把用户修改作为一次新办理。
it('网络未知后只执行查询，不调用第二次写入', async () => {
  const write = vi.fn().mockRejectedValue(new Error('network'));
  const read = vi.fn().mockResolvedValue(undefined);
  const task = operation(write, read);
  await expect(task.run({ reason: '原稿' })).rejects.toThrow();
  expect(task.unknown.value).toBe(true);
  await task.run({ reason: '修改稿' });
  expect(write).toHaveBeenCalledTimes(1);
  expect(read).toHaveBeenCalledWith(write.mock.calls[0]?.[0].requestId);
  expect(task.unknown.value).toBe(true);
});

// 失败重试不新建请求号，冲突后先展示最新资料。
it('已知失败重试沿用原号，冲突后禁止覆盖', async () => {
  const write = vi
    .fn()
    .mockRejectedValueOnce({ code: 429 })
    .mockRejectedValue({ code: 409 });
  const read = vi.fn();
  const task = operation(write, read);
  await expect(task.run({ amount: '30.00' })).rejects.toMatchObject({
    code: 429,
  });
  await expect(task.run({ amount: '30.00' })).rejects.toMatchObject({
    code: 409,
  });
  expect(task.conflict.value).toBe(true);
  await task.run({ amount: '40.00' });
  expect(write).toHaveBeenCalledTimes(2);
  expect(write.mock.calls[1]?.[0]).toEqual(write.mock.calls[0]?.[0]);
  expect(read).toHaveBeenCalledOnce();
});

// 送审时只用原单最新动作。
it('回读有权送审且无冲突才能打开确认', () => {
  const row = {
    actions: ['SUBMIT'],
    caseId: '1',
    version: '2',
    revisionNo: '1',
  };
  expect(submission(row, { posts: [{ shortage: 1 }] })).toBe(false);
  expect(submission(row, { actions: ['EDIT'] })).toBe(false);
  expect(submission(row, undefined)).toBe(false);
  expect(
    submission(row, { actions: ['SUBMIT'], posts: [{ shortage: 0 }] }),
  ).toBe(true);
});

// 锁期时经办只能查看和使用服务端授予的核查动作。
it('锁期阻止确认生效及确认取消，转核查按原单动作显示', () => {
  const row = { actions: ['VIEW', 'APPLY', 'CONFIRM_CANCEL', 'BLOCK'] };
  const detail = { lockCheck: '锁定期冲突' };
  expect(confirmation(row, 'APPLY', detail)).toBe(false);
  expect(confirmation(row, 'CONFIRM_CANCEL', detail)).toBe(false);
  expect(verification(row, detail)).toBe('BLOCK');
  expect(verification({ actions: ['RECHECK'] }, detail)).toBeUndefined();
  expect(verification({ actions: ['VIEW'] }, detail)).toBeUndefined();
});

// 无对照不可确认，缺额阻断生效但允许解除预占。
it('仅当前获准的原单可确认，缺额不阻断取消', () => {
  const row = { actions: ['APPLY', 'CONFIRM_CANCEL'] };
  expect(confirmation(row, 'APPLY')).toBe(false);
  expect(confirmation(row, 'APPLY', { posts: [{ shortage: 2 }] })).toBe(false);
  expect(
    confirmation(row, 'CONFIRM_CANCEL', { posts: [{ shortage: 2 }] }),
  ).toBe(true);
  expect(confirmation({ actions: ['VIEW'] }, 'APPLY', {})).toBe(false);
  expect(confirmation(row, 'APPLY', {})).toBe(true);
});

// P118 核对原单进度与授权，不把期间锁当作取消禁令。
it('待生效且有复核动作才可锁期取消，执行受阻、撤权均不可', () => {
  const row = { progress: '待生效', actions: ['APPLY', 'CONFIRM_CANCEL'] };
  const lock = { lockCheck: '锁定期冲突' };
  expect(confirmation(row, 'CONFIRM_CANCEL', lock)).toBe(true);
  expect(confirmation(row, 'APPLY', lock)).toBe(false);
  expect(
    confirmation({ ...row, progress: '执行受阻' }, 'CONFIRM_CANCEL', lock),
  ).toBe(false);
  expect(
    confirmation({ ...row, actions: ['VIEW'] }, 'CONFIRM_CANCEL', lock),
  ).toBe(false);
});
