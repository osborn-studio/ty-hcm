// 手机输入法弹出时页面高度不变，底部按钮要让到输入法上面。
import { effectScope } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import { useKeyboardInset } from '../keyboard';

// 只模拟浏览器给出的可见高度。
function viewport(height: number, scale = 1) {
  const target = Object.assign(new EventTarget(), {
    height,
    offsetTop: 0,
    scale,
  });
  vi.stubGlobal('visualViewport', target);
  return target;
}
afterEach(() => vi.unstubAllGlobals());

it('输入法占多高就让多高，收起后回到原位', () => {
  vi.stubGlobal('innerHeight', 844);
  const view = viewport(844);
  const scope = effectScope();
  const inset = scope.run(() => useKeyboardInset());
  expect(inset?.value).toBe(0);
  view.height = 508;
  view.dispatchEvent(new Event('resize'));
  expect(inset?.value).toBe(336);
  view.height = 844;
  view.dispatchEvent(new Event('resize'));
  expect(inset?.value).toBe(0);
  scope.stop();
});

// 地址栏收放和双指放大都会改变可见高度，不能当成输入法。
it('地址栏收放和放大页面时按钮不动，离开后不再监听', () => {
  vi.stubGlobal('innerHeight', 844);
  const view = viewport(790);
  const scope = effectScope();
  const inset = scope.run(() => useKeyboardInset());
  expect(inset?.value).toBe(0);
  Object.assign(view, { height: 422, scale: 2 });
  view.dispatchEvent(new Event('resize'));
  expect(inset?.value).toBe(0);
  scope.stop();
  Object.assign(view, { height: 422, scale: 1 });
  view.dispatchEvent(new Event('resize'));
  expect(inset?.value).toBe(0);
});
