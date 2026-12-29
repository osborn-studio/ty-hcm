// 抽屉在原快照内打开获权经办窗口，避免跳转丢掉当前名单。
import { expect, it, vi } from 'vitest';

import { localEntry } from '../entry';

vi.mock('#/api', () => ({ onPersonnelClear: vi.fn() }));

// 未拿到定位时沿用名册重选流程。
it('只为当前工作获准的资料动作打开弹窗', () => {
  expect(localEntry('phone', { personId: '7', actions: ['changePhone'] })).toBe(
    'phone',
  );
  expect(
    localEntry('identity', { personId: '7', actions: ['changePhone'] }),
  ).toBeUndefined();
  expect(localEntry('card', { actions: ['requestCard'] })).toBeUndefined();
});

// 按同一公司、日期和快照重新读取，不能从网址拼装办理上下文。
it('办理只消费一次工作定位，缺上下文时不读资料', async () => {
  const { readEntry } = await import('../read');
  const { rememberDaily } = await import('../../roster-context');
  const query = { day: '2026-12-28', key: 'current', snapshot: 'fixed' };
  const row = { key: 'current', actions: ['changePhone'], personId: '01' };
  const read = vi.fn(async () => ({ snapshot: 'fixed', items: [row] }));
  rememberDaily('phone', query, row.key);
  const selection = await readEntry('phone', row.key, read);
  expect(selection.row).toEqual(row);
  await expect(readEntry('phone', row.key, read)).rejects.toMatchObject({
    code: 409,
  });
  expect(read).toHaveBeenCalledTimes(1);
  expect(read).toHaveBeenCalledWith(query);
});
