// 账套墙钟和到期时间只使用响应中的时区与服务端判定时刻。
import { describe, expect, it } from 'vitest';

import {
  formatScopeTime,
  scopeExpiry,
  wallTime as toBookInput,
  zonedInstant as toBookInstant,
} from '#/views/app/permission/role/scope-time';

// 原样复跑独立卡样本，格式化使用测试账套和原时区。
function formatBookTime(value: string, timeZone: string, locale = 'zh-CN') {
  return formatScopeTime(
    value,
    { bookId: '1', evaluatedAt: '', timeZone },
    locale,
  );
}
// 按原值检查统一时刻算法返回的重核毫秒。
function nextScopeExpiry(...args: Parameters<typeof scopeExpiry>) {
  return scopeExpiry(...args).delay;
}

describe('账套时间转换', () => {
  it('上海 UTC 样本显示北京时间且不受浏览器时区影响', () => {
    expect(
      formatBookTime('2026-12-31T10:00:00Z', 'Asia/Shanghai', 'zh-CN'),
    ).toBe('2026-12-31 18:00:00（北京时间）');
    expect(toBookInput('2026-12-31T10:00:00Z', 'Asia/Shanghai')).toBe(
      '2026-12-31T18:00:00',
    );
  });

  it('纽约普通日期可互转，夏令时不存在或重叠时不提交', () => {
    expect(toBookInstant('2026-01-15T12:00:00', 'America/New_York')).toBe(
      '2026-01-15T17:00:00.000Z',
    );
    expect(toBookInstant('2026-03-08T02:30:00', 'America/New_York')).toBe(
      undefined,
    );
    expect(toBookInstant('2026-11-01T01:30:00', 'America/New_York')).toBe(
      undefined,
    );
  });

  it('无效时区和非法日期不显式推算', () => {
    expect(formatBookTime('2026-12-31T10:00:00Z', 'Invalid/Zone')).toBe('');
    expect(toBookInstant('2026-02-30T10:00:00', 'Asia/Shanghai')).toBe(
      undefined,
    );
  });
});

describe('到期相对时间', () => {
  const context = {
    bookId: '1',
    timeZone: 'Asia/Shanghai',
    evaluatedAt: '2026-12-31T09:59:59.000Z',
  };

  it('按服务端判定时刻计算，纳秒截止保守到毫秒', () => {
    expect(
      nextScopeExpiry([{ until: '2026-12-31T10:00:00.123456789Z' }], context),
    ).toBe(1123);
  });

  it('到期和上下文异常立即重核，合法空集不设时点', () => {
    expect(nextScopeExpiry([{ until: '2026-12-31T10:00:00Z' }], context)).toBe(
      1000,
    );
    expect(nextScopeExpiry([{ until: '2026-12-31T09:59:59Z' }], context)).toBe(
      0,
    );
    expect(nextScopeExpiry([], context)).toBe(undefined);
    expect(
      nextScopeExpiry([{ until: '2026-12-31T10:00:00Z' }], {
        ...context,
        evaluatedAt: '',
      }),
    ).toBe(0);
  });

  it('业务日末日的账套午夜也纳入最早重核点', () => {
    expect(
      nextScopeExpiry(
        [
          {
            until: '2027-01-02T00:00:00Z',
            dateFrom: '2026-12-31',
            dateTo: '2026-12-31',
          },
        ],
        { ...context, evaluatedAt: '2026-12-31T15:59:59Z' },
      ),
    ).toBe(1000);
  });
});
