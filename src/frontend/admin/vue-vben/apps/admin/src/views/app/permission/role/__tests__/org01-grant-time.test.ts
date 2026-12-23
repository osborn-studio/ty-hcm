// 账套时刻转换只使用已获权 IANA 时区，设备区域设置不参与授权判定。
import { describe, expect, it } from 'vitest';

import {
  contextIssue,
  formatScopeTime,
  scopeExpiry,
  wallTime,
  zonedInstant,
} from '../scope-time';

const shanghai = {
  bookId: '1',
  timeZone: 'Asia/Shanghai',
  evaluatedAt: '2026-12-31T07:59:58.9999999Z',
};

describe('账套时刻转换', () => {
  it('上海原始时点与指定样例一致，并保留上限的小数精度', () => {
    const original = '2026-12-31T10:00:00.123456789Z';
    expect(wallTime('2026-12-31T10:00:00Z', shanghai.timeZone)).toBe(
      '2026-12-31T18:00:00',
    );
    expect(formatScopeTime('2026-12-31T10:00:00Z', shanghai)).toBe(
      '2026-12-31 18:00:00（北京时间）',
    );
    expect(zonedInstant('2026-12-31T18:00:00', shanghai.timeZone)).toBe(
      '2026-12-31T10:00:00.000Z',
    );
    expect(
      zonedInstant('2026-12-31T18:00:00', shanghai.timeZone, original),
    ).toBe(original);
    expect(zonedInstant(original, shanghai.timeZone)).toBe(original);
  });

  it('非上海账套按自身时区转换，不使用固定偏移或浏览器时区', () => {
    expect(wallTime('2026-12-31T10:00:00Z', 'America/New_York')).toBe(
      '2026-12-31T05:00:00',
    );
    expect(zonedInstant('2026-07-01T10:00:00', 'America/New_York')).toBe(
      '2026-07-01T14:00:00.000Z',
    );
    expect(zonedInstant('2027-01-01T00:00:00', 'Asia/Kathmandu')).toBe(
      '2026-12-31T18:15:00.000Z',
    );
  });

  it('夏令时缺口和重叠在偏移明确前禁止提交', () => {
    const zone = 'America/New_York';
    expect(zonedInstant('2026-03-08T02:30:00', zone)).toBeUndefined();
    expect(zonedInstant('2026-03-08T01:59:59', zone)).toBe(
      '2026-03-08T06:59:59.000Z',
    );
    expect(zonedInstant('2026-03-08T03:00:00', zone)).toBe(
      '2026-03-08T07:00:00.000Z',
    );
    expect(zonedInstant('2026-11-01T01:30:00', zone)).toBeUndefined();
    expect(zonedInstant('2026-11-01T01:30:00-04:00', zone)).toBe(
      '2026-11-01T05:30:00.000Z',
    );
    expect(wallTime('2026-11-01T06:30:00Z', zone)).toBe('2026-11-01T01:30:00');
  });

  it('拒绝无偏移日期、非法日历、缺失或非法时区及同账双源冲突', () => {
    expect(
      zonedInstant('2026-02-30T10:00:00', 'Asia/Shanghai'),
    ).toBeUndefined();
    expect(wallTime('2026-12-31 10:00', 'Asia/Shanghai')).toBe('');
    expect(formatScopeTime('2026-12-31T10:00:00Z', undefined)).toBe('');
    expect(contextIssue(shanghai, { ...shanghai, timeZone: '' })).toBe(
      'missing',
    );
    expect(contextIssue({ ...shanghai, timeZone: 'Mars/Base' })).toBe(
      'invalid',
    );
    expect(
      contextIssue(shanghai, { ...shanghai, timeZone: 'America/New_York' }),
    ).toBe('conflict');
    expect(
      contextIssue(shanghai, { ...shanghai, bookId: '2', evaluatedAt: '' }),
    ).toBe('conflict');
  });
});

describe('服务端相对到期', () => {
  it('秒以下精度保守下取整，设备时间不参与剩余时长计算', () => {
    expect(scopeExpiry([{ until: '2026-12-31T08:00:00Z' }], shanghai)).toEqual({
      delay: 1000,
      invalid: false,
    });
  });

  it('响应声称有效但期限已到时立即判为矛盾并重核', () => {
    expect(
      scopeExpiry([{ until: '2026-12-31T07:59:58.9999999Z' }], shanghai),
    ).toEqual({ delay: 0, invalid: true });
    expect(scopeExpiry([{ until: 'not-a-time' }], shanghai)).toEqual({
      delay: 0,
      invalid: true,
    });
    expect(scopeExpiry([], { ...shanghai, evaluatedAt: '' })).toEqual({
      delay: 0,
      invalid: true,
    });
  });

  it('独立来源各自安排重核，业务日含首末且末日午夜可成为最早边界', () => {
    const context = {
      ...shanghai,
      evaluatedAt: '2026-12-31T15:00:00Z',
    };
    expect(
      scopeExpiry(
        [
          { dateTo: '2026-12-31', until: '2027-01-01T10:00:00Z' },
          { until: '2027-01-02T10:00:00Z' },
        ],
        context,
      ),
    ).toEqual({ delay: 3_600_000, invalid: false });
    expect(scopeExpiry([], context)).toEqual({ invalid: false });
  });
});

// 回拨时两个墙钟相同，仅能凭该刻实际 UTC 偏移区分。
it('回拨前后分别显示准确偏移并保留小数秒，不把未到期舍入到整秒', () => {
  const ny = { ...shanghai, timeZone: 'America/New_York' };
  expect(formatScopeTime('2026-11-01T05:30:00.000000001Z', ny)).toMatch(
    /01:30:00.000000001.*UTC-04:00/u,
  );
  expect(formatScopeTime('2026-11-01T06:30:00Z', ny)).toContain('UTC-05:00');
  expect(
    scopeExpiry(
      [{ dateFrom: '2027-01-01', until: '2027-01-02T01:00:00Z' }],
      shanghai,
    ).invalid,
  ).toBe(true);
});

// 当前来源不能因服务端漏掉授权截止而无限期展示。
it('有效来源必须有可核验的截止', () => {
  expect(scopeExpiry([{ until: '' }], shanghai)).toEqual({
    delay: 0,
    invalid: true,
  });
});
