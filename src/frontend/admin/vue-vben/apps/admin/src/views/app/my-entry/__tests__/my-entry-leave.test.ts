// 由用户选择是否保存，保存未成功不可丢弃所填内容。
import { ref } from 'vue';

import { expect, it, vi } from 'vitest';

import { leaveDecision } from '../leave';

it('无修改直接返回，有修改必须明确选择，保存失败仍留在本页', async () => {
  const dirty = ref(false);
  const save = vi.fn().mockResolvedValue(false);
  const guard = leaveDecision(dirty, save);
  expect(await guard.ask()).toBe(true);
  dirty.value = true;
  const waiting = guard.ask();
  expect(guard.open.value).toBe(true);
  await guard.choose('save');
  expect(await waiting).toBe(false);
  expect(dirty.value).toBe(true);
  const discard = guard.ask();
  await guard.choose('discard');
  expect(await discard).toBe(true);
  expect(save).toHaveBeenCalledTimes(1);
});
