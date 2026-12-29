// 抽屉在原快照内打开获权经办窗口，避免跳转丢掉当前名单。
import { expect, it } from 'vitest';
import { localEntry } from '../entry';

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
