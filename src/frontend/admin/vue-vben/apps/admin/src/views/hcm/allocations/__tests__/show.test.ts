// 影响数量、时刻和名称的写法：读不到就说明，不补 0，也不用横线。
import { expect, it, vi } from 'vitest';

import { countText, joinNames, momentText } from '../show';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

it.each(['0', '12', '9007199254740993'])('有效数量 %s 原样显示', (value) => {
  expect(countText(value)).toBe(value);
});

it.each([undefined, '', '-1', '1.5', '1e3', ' 1'])(
  '数量 %s 不可信时写没有读到',
  (value) => {
    expect(countText(value)).toBe('osAccess.hcm.unread');
  },
);

it('时刻按指定时区显示并写明时区', () => {
  expect(momentText('2027-06-30T15:59:59Z', 'Asia/Shanghai')).toBe(
    '2027-06-30 23:59:59（北京时间）',
  );
});

it('没有时刻返回空，无法解析时保留原文', () => {
  expect(momentText(undefined)).toBe('');
  expect(momentText('待核对', 'Asia/Shanghai')).toBe('待核对');
});

it('名称用顿号连接，没有名称的写没有读到', () => {
  expect(joinNames(['一店', undefined, '二店'])).toBe(
    '一店、osAccess.hcm.unread、二店',
  );
});
