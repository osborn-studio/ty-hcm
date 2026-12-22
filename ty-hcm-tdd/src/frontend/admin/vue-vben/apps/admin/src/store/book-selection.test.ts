// 账套选择只依据后端核准候选，撤权后必须重新选择。
import { describe, expect, it } from 'vitest';

import { bookState, createBookFence } from './book-selection';

describe('账套选择状态', () => {
  it('空候选或全部候选无效时限制进入', () => {
    expect(bookState([], '', false)).toEqual({ mode: 'limited', bookId: '' });
    expect(
      bookState(['', '0', '01', '-1', '+1', '1.0', ' 1', '1 '], '', false),
    ).toEqual({ mode: 'limited', bookId: '' });
  });

  it('过滤无效候选并去重，全程保留大整数字符串', () => {
    const largeId = '900719925474099312345678901234567890';
    expect(
      bookState(['01', largeId, largeId, '2', '2'], largeId, false),
    ).toEqual({ mode: 'ready', bookId: largeId });
    expect(bookState(['01', largeId, largeId], '', false)).toEqual({
      mode: 'ready',
      bookId: largeId,
    });
  });

  it('要求重选或原选中失效时，即使仅剩一个候选也必须重选', () => {
    expect(bookState(['7'], '7', true)).toEqual({ mode: 'select', bookId: '' });
    expect(bookState(['7'], '8', false)).toEqual({
      mode: 'select',
      bookId: '',
    });
    expect(bookState(['7'], '07', false)).toEqual({
      mode: 'select',
      bookId: '',
    });
  });

  it('有效选中直接就绪，未选中按候选数量直达或待选', () => {
    expect(bookState(['7', '8'], '8', false)).toEqual({
      mode: 'ready',
      bookId: '8',
    });
    expect(bookState(['7'], '', false)).toEqual({ mode: 'ready', bookId: '7' });
    expect(bookState(['7', '8'], '', false)).toEqual({
      mode: 'select',
      bookId: '',
    });
  });
});

describe('账套切换响应栅栏', () => {
  it('新捕获和显式失效都拒绝旧响应', () => {
    const fence = createBookFence();
    expect(fence.current(0)).toBe(false);

    const first = fence.capture();
    expect(fence.current(first)).toBe(true);
    expect(fence.current(first + 1)).toBe(false);

    const second = fence.capture();
    expect(second).toBeGreaterThan(first);
    expect(fence.current(first)).toBe(false);
    expect(fence.current(second)).toBe(true);

    fence.invalidate();
    expect(fence.current(second)).toBe(false);
    const third = fence.capture();
    expect(fence.current(third)).toBe(true);
  });

  it('不同实例的票据和失效操作互不影响', () => {
    const firstFence = createBookFence();
    const secondFence = createBookFence();
    const firstTicket = firstFence.capture();
    const secondTicket = secondFence.capture();

    firstFence.invalidate();
    expect(firstFence.current(firstTicket)).toBe(false);
    expect(secondFence.current(secondTicket)).toBe(true);

    const nextSecondTicket = secondFence.capture();
    expect(secondFence.current(secondTicket)).toBe(false);
    expect(secondFence.current(nextSecondTicket)).toBe(true);
  });
});
