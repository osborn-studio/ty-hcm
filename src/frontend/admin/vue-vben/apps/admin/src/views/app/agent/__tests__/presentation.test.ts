// 显示给本人和管理员看的文字。电脑名字是对方自报的，只当普通文字。
import { expect, it, vi } from 'vitest';

import {
  channelText,
  deviceText,
  lastUsed,
  leftText,
  scopesText,
  statusView,
  timeText,
} from '../presentation';

// 用真实的中文词条核对。
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));

const at = (minute: number, second = 0) =>
  new Date(2027, 0, 1, 9, minute, second).toISOString(); // 按本机时区构造

it('电脑名字去掉控制字符和改变方向的字符，太长时截短', () => {
  expect(deviceText('模拟电脑')).toBe('模拟电脑');
  // 改变方向的字符能让名字看起来像另一台电脑。
  expect(deviceText('a\u202Eb\u0007c\nd')).toBe('abcd');
  expect(deviceText('<b>x</b>')).toBe('<b>x</b>');
  expect([...deviceText('长'.repeat(200))]).toHaveLength(64);
  for (const empty of [undefined, '', '  ', '\u200B'])
    expect(deviceText(empty)).toBe('没有名字');
});

// 来源也由对方填写，可能冒充。
it('来源只有两种说法，不认识的不照抄', () => {
  expect(channelText('cli')).toBe('命令行');
  expect(channelText('mcp')).toBe('MCP');
  expect(channelText('系统管理员')).toBe('不认识的来源');
  expect(channelText(undefined)).toBe('不认识的来源');
});

// 顺序固定，几台电脑才好对比。
it('能读哪几项按固定顺序写中文', () => {
  expect(scopesText(['position:read', 'profile:self', 'org:read'])).toBe(
    '本人资料、组织、岗位',
  );
  expect(scopesText(['todo:self'])).toBe('本人待办');
  expect(scopesText(undefined)).toBe('');
});

// 没有时间时留空，不写成某个日期。
it('时间按本机时区显示，没有时写空', () => {
  expect(timeText(at(5))).toBe('2027-01-01 09:05');
  expect(timeText('')).toBe('');
  expect(timeText(undefined)).toBe('');
});

it.each([
  [at(10), at(0), '10 分 0 秒'],
  [at(10), at(8, 55), '1 分 5 秒'],
  [at(10), at(9, 50), '10 秒'],
  // 这台设备的时间可能不准，所以不说死。
  [at(10), at(10), '可能已经过期'],
  [at(10), at(30), '可能已经过期'],
])('到 %s 失效，现在 %s，剩余写「%s」', (until, now, text) => {
  expect(leftText(until, at(0), Date.parse(now))).toBe(text);
});

// 本机时间慢了，剩余时间不能比短码的有效期还长。
it('剩余时间不超过短码本来的有效期', () => {
  const early = new Date(2027, 0, 1, 8, 0).getTime();
  expect(leftText(at(10), at(0), early)).toBe('10 分 0 秒');
  expect(leftText('', '', early)).toBe('可能已经过期');
});

// 到期、撤销和失效的下一步不同，要分得清。
it('四种状态各有说法，失效时说明原因', () => {
  expect(statusView('ACTIVE')).toMatchObject({ active: true, text: '有效' });
  expect(statusView('EXPIRED')).toMatchObject({
    active: false,
    text: '已到期',
  });
  expect(statusView('REVOKED').text).toBe('已撤销');
  expect(statusView('INVALID').text).toBe('已失效');
  expect(statusView('INVALID').hint).toContain('重新登录');
  // 不认识的状态不当作有效。
  expect(statusView('NEW')).toMatchObject({ active: false, text: '已失效' });
});

it('最后使用取全部电脑里最近的一次', () => {
  const rows = [
    { lastUsedAt: at(5) },
    { lastUsedAt: '' },
    { lastUsedAt: at(30) },
    { lastUsedAt: undefined },
  ] as never;
  expect(lastUsed(rows)).toBe('2027-01-01 09:30');
  expect(lastUsed([{ lastUsedAt: '' }] as never)).toBe('');
});
