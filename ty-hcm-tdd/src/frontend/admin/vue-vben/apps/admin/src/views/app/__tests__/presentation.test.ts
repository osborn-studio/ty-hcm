// 独立展示工具只处理业务日期和本地化文案，不读取账套字段或浏览器区域设置。
import { afterEach, expect, it, vi } from 'vitest';

import { ownerLabel, periodLabel, zoneLabel } from '../presentation';

afterEach(() => {
  vi.unstubAllEnvs();
});

it('将首个失效日转换为最后有效日，并支持中英文开放尾段', () => {
  expect(periodLabel('2026-11-07', '2026-12-20', 'zh-CN')).toBe(
    '2026-11-07 至 2026-12-19',
  );
  expect(periodLabel('2026-11-07', '2026-12-20', 'en-US')).toBe(
    '2026-11-07 to 2026-12-19',
  );
  expect(periodLabel('2026-11-07', undefined, 'zh-CN')).toBe(
    '自 2026-11-07 起长期有效',
  );
  expect(periodLabel('2026-11-07', '', 'en-US')).toBe('From 2026-11-07 onward');
});

it('正确处理闰日、跨月和单天期间', () => {
  expect(periodLabel('2024-02-28', '2024-03-01', 'zh-CN')).toBe(
    '2024-02-28 至 2024-02-29',
  );
  expect(periodLabel('2024-02-29', '2024-03-01', 'en-US')).toBe(
    '2024-02-29 to 2024-02-29',
  );
});

it('拒绝不存在的日期、非严格格式和倒置期间', () => {
  for (const from of [
    '',
    '2023-02-29',
    '2024-02-30',
    '2026-2-01',
    '2026-01-01T00:00:00Z',
  ]) {
    expect(periodLabel(from, undefined, 'zh-CN')).toBe('暂时无法读取');
  }
  for (const until of ['2024-02-30', '2026-11-07', '2026-11-06']) {
    expect(periodLabel('2026-11-07', until, 'en-US')).toBe(
      'Temporarily unavailable',
    );
  }
});

it('日期转换不依赖浏览器时区', () => {
  for (const timeZone of ['UTC', 'Pacific/Kiritimati', 'America/Adak']) {
    vi.stubEnv('TZ', timeZone);
    expect(periodLabel('2024-02-28', '2024-03-01', 'zh-CN')).toBe(
      '2024-02-28 至 2024-02-29',
    );
  }
});

it('上海显示北京时间，其他时区显示真实本地化名称', () => {
  expect(zoneLabel('Asia/Shanghai', 'zh-CN')).toBe('北京时间');
  expect(zoneLabel('Asia/Shanghai', 'en-US')).toBe('Beijing Time');
  expect(zoneLabel('America/New_York', 'zh-CN', '2026-01-01')).toBe(
    '北美东部标准时间',
  );
  expect(zoneLabel('America/New_York', 'en-US', '2026-01-01')).toBe(
    'Eastern Standard Time',
  );
});

it('无效时区不回显原始技术码', () => {
  expect(zoneLabel('Invalid/Zone', 'zh-CN')).toBe('暂时无法读取');
  expect(zoneLabel('Invalid/Zone', 'en-US')).toBe('Temporarily unavailable');
});

it('负责人正常状态保留真实名称和纯数字名称', () => {
  expect(ownerLabel('李店长', 'ready', 'zh-CN')).toBe('李店长');
  expect(ownerLabel('Store Lead 7', 'ready', 'en-US')).toBe('Store Lead 7');
  expect(ownerLabel('123', 'ready', 'zh-CN')).toBe('123');
  expect(ownerLabel(undefined, 'ready', 'en-US')).toBe('Not configured');
});

it('负责人未配置、无权和失败状态各自显示准确', () => {
  expect(ownerLabel('旧姓名', 'empty', 'zh-CN')).toBe('未配置');
  expect(ownerLabel(undefined, 'empty', 'en-US')).toBe('Not configured');
  expect(ownerLabel('旧姓名', 'hidden', 'zh-CN')).toBe('');
  expect(ownerLabel(undefined, 'hidden', 'en-US')).toBe('');
  expect(ownerLabel('旧姓名', 'failed', 'zh-CN')).toBe('暂时无法读取');
  expect(ownerLabel(undefined, 'failed', 'en-US')).toBe(
    'Temporarily unavailable',
  );
});

it('时区按观察日处理夏令时，不用固定冬季日期', () => {
  expect(zoneLabel('America/New_York', 'en-US', '2026-07-01')).toBe(
    'Eastern Daylight Time',
  );
  expect(zoneLabel('', 'zh-CN')).toBe('暂时无法读取');
});
