// 业务请求使用虚构标识，覆盖并发、未知结果与冲突。
import { expect, it, vi } from 'vitest';

import zh from '../../../locales/langs/zh-CN/personnel.json';
import { clearPersonnel } from '../../../stores/personnel';
import {
  companyDay,
  personnelCommand,
  personnelMessage,
  personnelPatch,
} from '../personnel-command';

// 实际中文词条，验证不会拼入接口原因或正文。
vi.mock('@vben/locales', () => ({
  $t: (key: string, args?: { seconds: number }) =>
    String(Reflect.get(zh, key.split('.')[1] ?? '')).replace(
      '{seconds}',
      String(args?.seconds),
    ),
}));

// 同一动作、同一内容按原号重试，连点合并。
it('原号重试，改内容换号，连点只发一次', async () => {
  const write = vi
    .fn()
    .mockRejectedValueOnce({ code: 429 })
    .mockResolvedValue('ok');
  const run = personnelCommand(write, vi.fn());
  const row = {
    staffNo: '0007',
    salary: '4500.50', // 重试时保持原金额文本
    version: '9223372036854775807',
  };
  await expect(run(row)).rejects.toEqual({ code: 429 });
  await Promise.all([run({ ...row }), run({ ...row })]);
  await run({ ...row, salary: '4500.51' });
  const sent = write.mock.calls.map(([input]) => input);
  expect(sent).toHaveLength(3);
  expect(sent[0]).toEqual({ ...row, requestId: expect.any(String) });
  expect(sent[1]).toEqual(sent[0]);
  expect(sent[2].requestId).not.toBe(sent[0].requestId);
});

// 查询失败也不允许再次送办。
it('结果未知时不论修改与否，只查原号', async () => {
  const write = vi.fn().mockRejectedValue({ code: 503 });
  const read = vi
    .fn()
    .mockRejectedValueOnce(new Error('回查中断'))
    .mockResolvedValue({ done: true, value: 'ok' });
  const run = personnelCommand(write, read);
  // 回查未成功前，新的输入不能覆盖原操作。
  await expect(run({ name: '甲' })).rejects.toEqual({ code: 503 });
  await expect(run({ name: '乙' })).rejects.toThrow();
  await expect(run({ name: '乙' })).resolves.toBe('ok');
  expect(read).toHaveBeenCalledTimes(2);
  expect(read).toHaveBeenLastCalledWith(write.mock.calls[0]?.[0].requestId);
  expect(write).toHaveBeenCalledOnce();
});

// 撤权后过期的操作不可再用。
it('失权后丢弃旧操作', async () => {
  const write = vi.fn();
  const run = personnelCommand(write, vi.fn());
  clearPersonnel();
  await expect(run({})).rejects.toMatchObject({ name: 'AbortError' });
  expect(write).not.toHaveBeenCalled();
});

// 只提交可写变化和显式清空。
it('保留长编号、原工号、显式清空、金额和企业日', () => {
  const values = {
    staffNo: '0007',
    id: '9223372036854775807',
    salary: '4500.50',
    note: '',
    other: 0, // 未获权的字段不随回填值提交
  };
  expect(
    personnelPatch({ note: '旧' }, values, ['id', 'staffNo', 'note', 'salary']),
  ).toEqual({
    values: {
      staffNo: '0007',
      id: '9223372036854775807',
      salary: '4500.50',
      note: '',
    },
    mask: ['id', 'staffNo', 'note', 'salary'],
  });
});

// 企业当地日期不以运行机器所在时区为准。
it('跨日时只采纳企业时区', () => {
  expect(companyDay('2026-12-22T18:00:00Z', 'Asia/Shanghai')).toBe(
    '2026-12-23',
  );
  expect(() => companyDay('2026-12-22T18:00:00', 'Asia/Shanghai')).toThrow();
});

// 分类不能泄露服务端内部原因。
it.each([
  [401, '重新登录'],
  [403, '当前没有权限，请重新核对'],
  [404, '当前没有权限，请重新核对'],
  [408, '换个网络'],
  [409, '最新'],
  [413, '20 MiB'],
  [429, '17 秒'],
  [503, '先核对'],
] as const)('错误 %s 的中文操作提示', (code, text) => {
  // 模拟后端返回原因、内部文案和限流时间。
  const result = personnelMessage({
    code,
    reason: 'PER_INTERNAL',
    message: '敏感内容',
    retryAfter: '17',
  });
  expect(result).toContain(text);
  expect(result).not.toMatch(/PER_|敏感内容/);
});

// 只是读清单时没有「结果没确认」这回事，直说没读到。
it('读取失败写没读到，不叫人先核对', () => {
  expect(personnelMessage({ code: 503 }, 'failed')).toContain('加载失败');
  expect(personnelMessage({ code: 403 }, 'failed')).toContain('没有权限');
});

// 请求自身触发清理时仍要向当前经办人说明失权原因。
it('当次失权不被旧请求取消提示覆盖', async () => {
  const save = async () => {
    clearPersonnel();
    throw Object.assign(new Error('失权'), { code: 403 });
  };
  const run = personnelCommand(save, vi.fn());
  await expect(run({})).rejects.toMatchObject({ code: 403 });
});

// 服务端没有收完就断开，没有办理。再点一次仍用原号原内容，不会重复。
it('网络太慢没传完时，用原号再送同样的内容', async () => {
  const write = vi.fn().mockRejectedValue({ code: 408 });
  const again = vi.fn().mockResolvedValue({ done: true, value: 'ok' });
  const run = personnelCommand(write, again);
  await expect(run({ name: '甲' })).rejects.toEqual({ code: 408 });
  await expect(run({ name: '甲' })).resolves.toBe('ok');
  expect(write).toHaveBeenCalledOnce();
  expect(again).toHaveBeenCalledWith(write.mock.calls[0]?.[0].requestId);
});
