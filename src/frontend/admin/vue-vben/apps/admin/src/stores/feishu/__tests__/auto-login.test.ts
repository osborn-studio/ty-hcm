// 在飞书里什么时候可以自动登录。规则是只试一次，本人退出后不试。
import { beforeEach, expect, it, vi } from 'vitest';

import {
  autoHeld,
  claimAuto,
  holdAuto,
  inFeishu,
  releaseAuto,
  settleAuto,
  spendAuto,
} from '../auto-login';

const minute = 60_000; // 一分钟的毫秒数
beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
});

it.each([
  ['Mozilla/5.0 (Windows NT 10.0) Chrome/120.0 Lark/7.1.0', true],
  ['Mozilla/5.0 (iPhone) Mobile Feishu/7.2.0', true],
  ['Mozilla/5.0 (Macintosh) Chrome/131.0 Safari/537.36', false],
  // 只认标识里的名称，不看系统和版本。
])('浏览器标识 %s', (agent, expected) => {
  const spy = vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(agent);
  expect(inFeishu()).toBe(expected);
  spy.mockRestore();
});

it('失败后不再自动试', () => {
  expect(claimAuto(0)).toBe(true);
  // 没有成功的结果，过多久都不再自动试。
  expect(claimAuto(1)).toBe(false);
  expect(claimAuto(600 * minute)).toBe(false);
});

it('刚自动登录成功又失效时停下，正常用过一阵后可以再试一次', () => {
  expect(claimAuto(0)).toBe(true);
  settleAuto(true, 0);
  expect(claimAuto(minute)).toBe(false);
  expect(claimAuto(6 * minute)).toBe(true);
});

it('从飞书入口进来成功后，失效时还有一次机会；失败则没有', () => {
  spendAuto(0);
  expect(claimAuto(1)).toBe(false);
  settleAuto(false, 2);
  // 入口成功以后马上失效，也允许自动试一次。
  expect(claimAuto(3)).toBe(true);
  expect(claimAuto(4)).toBe(false);
});

it('本人退出后所有标签页都不自动登录，直到主动打开飞书入口', () => {
  holdAuto();
  expect(autoHeld()).toBe(true);
  // 标记放在同源共享的存储里，不含任何身份。
  expect(JSON.stringify(localStorage)).not.toMatch(/token|user/i);
  releaseAuto();
  expect(autoHeld()).toBe(false);
});
