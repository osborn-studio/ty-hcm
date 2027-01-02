// 短码从网址里来，只在内存里等本人登录，地址和存储里都不能留下。
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import {
  captureVisit,
  holdVisit,
  stashVisit,
  takeVisit,
  visitWaiting,
} from '../visit';

const clean = '/#/agent-login'; // 去掉短码后的地址

/** 两处存储的全部内容。 */
function stored() {
  return JSON.stringify([{ ...localStorage }, { ...sessionStorage }]);
}

/** 当前地址，不含域名。 */
function address() {
  const { hash, pathname, search } = window.location;
  return `${pathname}${search}${hash}`;
}

// 每条从干净的地址和存储开始。
beforeEach(() => {
  vi.useFakeTimers();
  takeVisit();
  localStorage.clear();
  sessionStorage.clear();
  window.history.replaceState(null, '', '/');
});
afterEach(() => vi.useRealTimers());

// 命令行给的几种写法都要能认。
it.each([
  '/agent-login?code=BCDF-GHJL',
  '/agent-login/?code=BCDF-GHJL&x=1',
  '/#/agent-login?code=BCDF-GHJL',
])('%s 取出短码后马上换掉地址，不多留一条历史', (from) => {
  window.history.replaceState(null, '', from);
  const count = window.history.length;
  captureVisit();
  expect(address()).toBe(clean);
  expect(window.history.length).toBe(count);
  // 短码只在内存里，不进任何存储。
  expect(stored()).not.toContain('BCDF');
  expect(visitWaiting()).toBe(true);
  expect(takeVisit()).toBe('BCDF-GHJL');
});

it('只能取一次，返回键或换一个人进来时已经没有了', () => {
  holdVisit('BCDF-GHJL');
  expect(takeVisit()).toBe('BCDF-GHJL');
  expect(takeVisit()).toBeUndefined();
  expect(visitWaiting()).toBe(false);
});

// 本人可能只打开了页面，短码自己输。
it('没有带短码也要记住要去这一页', () => {
  window.history.replaceState(null, '', '/agent-login');
  captureVisit();
  expect(address()).toBe(clean);
  expect(visitWaiting()).toBe(true);
  expect(takeVisit()).toBe('');
});

// 地址相近的不能误认。
it('其他地址原样保留', () => {
  for (const other of [
    '/?code=BCDF-GHJL#/app/workbench',
    '/agent-login-other?code=BCDF-GHJL',
    '/#/agent-login-other?code=BCDF-GHJL',
  ]) {
    window.history.replaceState(null, '', other);
    captureVisit();
    expect(address()).toBe(other);
    expect(visitWaiting()).toBe(false);
  }
});

// 短码 10 分钟失效，过后再登录的可能是另一个人。
it('等了 10 分钟还没登录，就不再带过去', () => {
  holdVisit('BCDF-GHJL');
  vi.advanceTimersByTime(600_000);
  expect(visitWaiting()).toBe(false);
  expect(takeVisit()).toBeUndefined();
});

// 网址可以随意拼，太长的内容没有用处。
it('过长的内容截短，重复的参数只取第一个', () => {
  window.history.replaceState(null, '', `/agent-login?code=${'B'.repeat(500)}`);
  captureVisit();
  expect(takeVisit()?.length).toBeLessThanOrEqual(32);
  window.history.replaceState(null, '', '/agent-login?code=BBBB&code=CCCC');
  captureVisit();
  expect(takeVisit()).toBe('BBBB');
  // 路由给的参数可能是数组或空。
  holdVisit(['DDDD', 'FFFF']);
  expect(takeVisit()).toBe('DDDD');
  holdVisit(null);
  expect(takeVisit()).toBe('');
});

// 在浏览器里用飞书登录要离开本页，内存会清空。
it('去飞书授权前暂存在本标签页，回来后马上删掉', () => {
  holdVisit('BCDF-GHJL');
  stashVisit();
  expect(JSON.stringify({ ...localStorage })).not.toContain('BCDF');
  expect(JSON.stringify({ ...sessionStorage })).toContain('BCDF');
  // 模拟整页重新加载：内存没有了，只剩本标签页的暂存。
  const kept = { ...sessionStorage };
  takeVisit();
  for (const [key, value] of Object.entries(kept))
    sessionStorage.setItem(key, value);
  window.history.replaceState(null, '', '/#/auth/feishu');
  captureVisit();
  expect(stored()).not.toContain('BCDF');
  expect(takeVisit()).toBe('BCDF-GHJL');
});

// 没有短码时，本标签页里什么都不留。
it('没有要去的页面时不暂存，取走后暂存也一起删掉', () => {
  stashVisit();
  expect(sessionStorage.length).toBe(0);
  holdVisit('BCDF-GHJL');
  stashVisit();
  takeVisit();
  expect(sessionStorage.length).toBe(0);
});

// 存着的内容坏了，不能让页面打不开。
it('暂存过期或损坏时当作没有', () => {
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  holdVisit('BCDF-GHJL');
  stashVisit();
  const [key = ''] = Object.keys({ ...sessionStorage });
  const kept = sessionStorage.getItem(key) ?? '';
  takeVisit();
  // 超过 10 分钟。
  sessionStorage.setItem(key, kept);
  vi.advanceTimersByTime(600_000);
  captureVisit();
  expect(visitWaiting()).toBe(false);
  // 内容被改坏。日志里不能带出原文。
  sessionStorage.setItem(key, '{BCDF');
  captureVisit();
  expect(visitWaiting()).toBe(false);
  expect(sessionStorage.length).toBe(0);
  expect(JSON.stringify(log.mock.calls)).not.toContain('BCDF');
  log.mockRestore();
});

// 刚打开的网址比以前暂存的新。
it('网址里有新短码时，不用暂存的旧短码', () => {
  holdVisit('BBBB-BBBB');
  stashVisit();
  window.history.replaceState(null, '', '/agent-login?code=CCCC-CCCC');
  captureVisit();
  expect(takeVisit()).toBe('CCCC-CCCC');
  expect(sessionStorage.length).toBe(0);
});
