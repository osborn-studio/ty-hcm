// 个人授权不依赖角色或人员原范围，整条核准事项与唯一对象同时提交。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { expect, it } from 'vitest';

import {
  closeIntent,
  directChange,
  initialGrant,
  instant,
  validPanel,
} from '../direct';

const panel = {
  userId: 31,
  bookId: '4',
  guardVersion: '9007199254740993',
  revision: 'r7',
  timeZone: 'Asia/Shanghai',
  catalog: {
    bookId: '4',
    items: [
      { id: 'attend', name: '考勤查看', objects: [{ id: '1', name: '甲店' }] },
      { id: 'salary', name: '薪酬查看', objects: [{ id: '2', name: '乙店' }] },
    ],
  },
  direct: [{ id: '44', version: '3', effect: 'ALLOW', status: 'PENDING' }],
} as AccessPanel;
// 检查客户端序列化后的实际字段，省略值不应成为传输参数。
function payload(value: unknown) {
  const json = JSON.stringify(value);
  return JSON.parse(json);
}
const grant = {
  itemId: 'attend',
  objectId: '1',
  until: '2099-01-03T19:00',
  dateFrom: '2099-01-01',
  dateTo: '2099-01-03',
  reason: ' 替班 ',
};
it('目标、账套和授权基准须属于本次核查', () => {
  expect(validPanel(panel, 31)).toBe(true);
  expect(validPanel(panel, 32)).toBe(false);
  expect(validPanel({ ...panel, revision: '' }, 31)).toBe(false);
  expect(validPanel({ ...panel, bookId: '5' }, 31)).toBe(false);
});
it('确认后立即生效由服务端定时，独立声明拒绝只发本次核准项和单个对象', () => {
  const request = directChange(panel, { ...initialGrant(), ...grant });
  expect(payload(request)).toEqual({
    userId: 31,
    revision: 'r7',
    guardVersion: panel.guardVersion,
    action: 'GRANT',
    requestKey: expect.any(String),
    ...grant,
    reason: '替班',
    // 上海账套的 19 点对应同日 11 点 UTC，与运行测试的时区无关。
    until: '2099-01-03T11:00:00.000Z',
  });
  // 自选时间转成带时区的原子时刻，业务日期保持原样。
  const form = {
    ...initialGrant(),
    ...grant,
    action: 'DENY',
    from: '2099-01-01T19:00',
  };
  expect(directChange(panel, form)).toMatchObject({
    action: 'DENY',
    from: '2099-01-01T11:00:00.000Z',
  });
});
it('拒绝空范围、跨事项对象、缺少原因、越界时间和日历归一化', () => {
  const form = { ...initialGrant(), ...grant };
  for (const bad of [
    { objectId: '' },
    { objectId: '2' },
    { itemId: '' },
    { reason: ' ' },
    { from: grant.until },
    { until: '' },
    { from: '坏时间' },
    { dateFrom: '2099-02-30' },
    { dateTo: '2098-12-31' },
    { action: 'ADMIN' },
  ]) {
    expect(directChange(panel, { ...form, ...bad })).toBeUndefined();
  }
  expect(instant('2099-02-30T12:00')).toBeUndefined();
  expect(instant('2099-01-01T00:00:00')).toBe(
    new Date('2099-01-01T00:00:00').toISOString(),
  );
});
it('撤销预约或生效记录只发原编号和版本，不能重放过期或未知记录', () => {
  const form = {
    ...initialGrant(),
    ...grant,
    action: 'REVOKE',
    recordId: '44',
  };
  expect(payload(directChange(panel, form))).toEqual({
    userId: 31,
    guardVersion: panel.guardVersion,
    revision: 'r7',
    requestKey: expect.any(String),
    action: 'REVOKE',
    recordId: '44',
    recordVersion: '3',
    reason: '替班',
  });
  expect(directChange(panel, { ...form, recordId: '777' })).toBeUndefined();
  const inactive = {
    ...panel,
    direct: panel.direct?.map((row) => ({ ...row, status: 'REVOKED' })),
  };
  expect(directChange(inactive, form)).toBeUndefined();
});

it.each([
  ['ascii', 'a'],
  ['非 BMP', '😀'],
])('直授原因按 Unicode 码点接受 %s 500 字并拒绝 501 字', (_, char) => {
  const form = { ...initialGrant(), ...grant, reason: char.repeat(500) };
  expect(directChange(panel, form)?.reason).toBe(char.repeat(500));
  expect(
    directChange(panel, { ...form, reason: char.repeat(501) }),
  ).toBeUndefined();
});

it('直授去除服务端识别的空白，保留 BOM、内部换行和原 NUL 规则', () => {
  const change = (reason: string) =>
    directChange(panel, { ...initialGrant(), ...grant, reason });
  expect(change(' \u0085\t')).toBeUndefined();
  const mixed = `\uFEFFa\n${'😀'.repeat(497)}`;
  expect(change(` \u0085${mixed}\u0085 `)?.reason).toBe(mixed);
  expect(change(`${mixed}a`)).toBeUndefined();
  expect(change('a\u0000b')?.reason).toBe('a\u0000b');
});

it('预约撤销只带上独立选择的撤回时刻，不能把原始起点当成撤回时间', () => {
  const revokeAt = '2090-02-03T06:00';
  const form = {
    ...initialGrant(),
    ...grant,
    action: 'REVOKE',
    recordId: '44',
    revokeAt,
  };
  expect(directChange(panel, form)?.from).toBe('2090-02-02T22:00:00.000Z');
  expect(
    directChange(panel, { ...form, revokeAt: '2020-02-03T06:00' }),
  ).toBeUndefined();
});

it('直授输入只按 panel 账套时区解释，缺失或歧义时禁止提交', () => {
  const york = { ...panel, timeZone: 'America/New_York' };
  const request = directChange(york, { ...initialGrant(), ...grant });
  expect(request?.until).toBe('2099-01-04T00:00:00.000Z');
  expect(instant('2026-11-01T01:30:00', 'America/New_York')).toBeUndefined();
  expect(instant('2026-03-08T02:30:00', 'America/New_York')).toBeUndefined();
  expect(validPanel({ ...panel, timeZone: '' }, 31)).toBe(false);
  expect(validPanel({ ...panel, timeZone: 'Mars/Base' }, 31)).toBe(false);
  expect(
    directChange({ ...panel, timeZone: '' }, { ...initialGrant(), ...grant }),
  ).toBeUndefined();
});

it('直授取消、关闭和 Esc 共用原值对照，提交中不得误关', () => {
  const draft = initialGrant();
  expect(closeIntent(draft, false)).toBe('close');
  draft.reason = '原因';
  expect(closeIntent(draft, false)).toBe('confirm');
  expect(closeIntent(draft, true)).toBe('busy');
  draft.reason = '';
  draft.itemId = 'attend';
  expect(closeIntent(draft, false)).toBe('confirm');
  draft.itemId = '';
  expect(closeIntent(draft, false)).toBe('close');
});

// 仅凭不同稳定键或普通页面折叠的空白不能区分对象。
it.each(['GRANT', 'DENY'])('个人直授 %s 拒绝同名同组的回填草稿', (action) => {
  const objects = [
    { id: '1', name: '甲 店', kind: 'STORE', group: '甲组' },
    { id: '2', name: '甲  店', kind: 'STORE', group: '甲组' },
  ];
  const items = panel.catalog?.items?.map((item) => ({ ...item, objects }));
  const catalog = panel.catalog && { ...panel.catalog, items };
  expect(
    directChange(
      { ...panel, catalog },
      { ...initialGrant(), ...grant, action },
    ),
  ).toBeUndefined();
});
