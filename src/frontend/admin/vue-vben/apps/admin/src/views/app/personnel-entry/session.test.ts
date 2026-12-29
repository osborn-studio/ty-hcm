// 命令受理、读回冲突和字段切换都只保留在当前表单中。
import { expect, it, vi } from 'vitest';

import { resolveDraft, resumeDraft, sendOnce, updateTerms } from './session';

// 将请求号替换为测试可核对的固定值，保留原回查分支。
vi.mock('#/api', () => ({
  personnelCommand: (
    write: (input: object) => Promise<unknown>,
    read: (id: string) => Promise<{ value: unknown }>,
  ) => {
    let waiting = false;
    return async (payload: object) => {
      if (waiting) {
        const result = await read('原号');
        return result.value;
      }
      try {
        return await write({ ...payload, requestId: '原号' });
      } catch (error) {
        waiting = true;
        throw error;
      }
    };
  },
}));

// 明确收到回执以前只能核对原命令。
it('响应丢失后原号原内容核对，即使表单变化也不发第二份', async () => {
  const send = vi
    .fn()
    .mockRejectedValueOnce(new Error('断开'))
    .mockResolvedValueOnce({ state: 'FILL' });
  const operation = sendOnce(send);
  const body = { terms: { amount: '100.01' } };
  await expect(operation(body)).rejects.toThrow('断开');
  body.terms.amount = '200';
  await expect(operation(body)).resolves.toEqual({ state: 'FILL' });
  expect(send.mock.calls).toEqual([
    [{ terms: { amount: '100.01' }, requestId: '原号' }],
    [{ terms: { amount: '100.01' }, requestId: '原号' }],
  ]);
});

// 回读不直接覆写本地改动，选择保留时也使用最新定位。
it('并发编辑先看最新稿，保留本人改过的值，未改字段采用新稿', () => {
  const old = { name: '小乔', amount: '4000', start: '2027-01-03' };
  const mine = { ...old, amount: '4900' };
  const latest = { ...old, amount: '4700', start: '2027-02-01' };
  const conflict = resolveDraft(old, mine, latest);
  expect(mine).toEqual({ ...old, amount: '4900' });
  expect(conflict).toEqual({ ...latest, amount: '4900' });
  expect(
    resumeDraft({
      content: { name: '小乔', terms: { store: '0005', amount: '4900' } },
    }),
  ).toEqual({
    name: '小乔',
    store: '0005',
    amount: '4900',
  });
});

// 已发起单不可跨公司，改店需清空旧岗位、上级、工资组和金额。
it('改安排时锁公司，门店变化清理旧选项', () => {
  const values = {
    company: '甲',
    store: '001',
    position: '甲店岗位',
    supervisor: '007',
    payGroup: '甲组',
    amount: '20',
  };
  expect(updateTerms(values, { company: '乙' }, true).company).toBe('甲');
  const changed = updateTerms(values, { store: '002' }, true);
  expect(changed.store).toBe('002');
  expect(changed.position).toBeUndefined();
  expect(changed.supervisor).toBeUndefined();
  expect(changed.payGroup).toBeUndefined();
  expect(changed.amount).toBeUndefined();
});

// 角色和用工类型切换后不可保留已经失效的理由。
it('劳务转全职清除免占理由，离开代录清除原因', () => {
  const values = {
    employment: 'LABOR',
    seat: 'EXEMPT',
    exemptReason: '临时',
    mode: 'PROXY',
    proxyKind: 'OTHER',
    proxyDetail: '说明',
  };
  const next = updateTerms(
    values,
    { employment: 'FULL_TIME', mode: 'SELF' },
    false,
  );
  expect(next.seat).toBe('COUNT');
  expect(next.exemptReason).toBeUndefined();
  expect(next.proxyKind).toBeUndefined();
  expect(next.proxyDetail).toBeUndefined();
});
