// 顶栏查找的文字多半是姓名，只在内存里交给目标页，用一次就清掉。
import { effectScope, nextTick } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import { ask, onAsked, takeAsked } from '../shell/asked';

// 每条都从没有待取的文字开始。
beforeEach(() => {
  takeAsked('/app/personnel');
  takeAsked('/app/workbench/pending');
});

it('目标页只能取走一次', () => {
  ask('/app/personnel', '张');
  expect(takeAsked('/app/personnel')).toBe('张');
  expect(takeAsked('/app/personnel')).toBe('');
});

it('别的页面取不到，也不会清掉', () => {
  ask('/app/personnel', '张');
  expect(takeAsked('/app/workbench/pending')).toBe('');
  expect(takeAsked('/app/personnel')).toBe('张');
});

it('已经停在目标页时，再查一次马上收到', async () => {
  const run = vi.fn();
  const scope = effectScope();
  scope.run(() => onAsked('/app/personnel', run));
  ask('/app/personnel', '张');
  await nextTick();
  ask('/app/personnel', '张'); // 同样的文字再查一次也要收到
  await nextTick();
  ask('/app/workbench/pending', '李');
  await nextTick();
  expect(run.mock.calls).toEqual([['张'], ['张']]);
  scope.stop();
});
