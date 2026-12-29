// 结果未知只查原单，已知失败复用本次操作请求号。
import { expect, it, vi } from 'vitest';

import { operation, submission } from './session';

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
