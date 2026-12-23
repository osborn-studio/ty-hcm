// 无界面副作用的会话生命周期回归。
import { effectScope, ref, watch } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import {
  forgetRoster,
  openRosterRow,
  resolveTarget,
  takeReturn,
} from '../roster-context';

// 共享虚构观察条件，测试不访问服务。
const position = {
  key: 'K',
  query: {
    day: '2026-12-23',
    staffNo: '0007',
    page: 2,
    size: 20,
    snapshot: 'old',
  },
  scroll: 51,
};

// 列表离开后，返回依据的寿命由当前会话决定。
function leave(valid: () => boolean, life = 1000) {
  const component = effectScope();
  const session = { valid, until: Date.now() + life, go: vi.fn() };
  const key = component.run(() => openRosterRow(position, session));
  component.stop();
  if (!key) throw new Error('缺少详情引用');
  return key;
}

// 每个用例后释放引用，避免跨用例观察。
afterEach(() => {
  forgetRoster();
  vi.useRealTimers();
});

// 授权到期即使无人询问，也必须通知详情撤下。
it('最早截止主动清理，详情订阅失效，旧响应不可回填', () => {
  vi.useFakeTimers();
  const key = leave(() => true);
  const clear = vi.fn();
  const stop = watch(() => Boolean(resolveTarget(key)), clear, {
    flush: 'sync',
  });
  vi.advanceTimersByTime(999);
  expect(clear).not.toHaveBeenCalled();
  vi.advanceTimersByTime(1);
  expect(clear).toHaveBeenCalledOnce();
  expect(resolveTarget(key)).toBeUndefined();
  expect(takeReturn()).toBeUndefined();
  expect(vi.getTimerCount()).toBe(0);
  stop();
});

// 旧授权监听和计时器必须随 old 引用一起失效。
it('切换引用不误清新引用，消费后不再订阅或计时', () => {
  vi.useFakeTimers();
  const allowed = ref(true);
  const old = leave(() => allowed.value);
  const newer = leave(() => true, 3000);
  expect(vi.getTimerCount()).toBe(1);
  allowed.value = false;
  vi.advanceTimersByTime(1000);
  expect(resolveTarget(old)).toBeUndefined();
  expect(resolveTarget(newer)?.key).toBe(position.key);
  expect(takeReturn()).toEqual(position);
  expect(vi.getTimerCount()).toBe(0);
});

// 同步切账后选择恢复，不依赖中途点开详情。
it('待选与重新选账出现在同一轮时，旧引用立即销毁', () => {
  const ready = ref(true);
  const key = leave(() => ready.value);
  ready.value = false;
  ready.value = true;
  expect(takeReturn()).toBeUndefined();
  expect(resolveTarget(key)).toBeUndefined();
});
