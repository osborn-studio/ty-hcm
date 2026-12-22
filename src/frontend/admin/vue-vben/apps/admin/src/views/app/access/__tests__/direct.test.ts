// 个人授权不依赖角色或人员原范围，整条核准事项与唯一对象同时提交。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { expect, it } from 'vitest';

import { directChange, initialGrant, instant, validPanel } from '../direct';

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
    until: new Date(grant.until).toISOString(),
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
    from: new Date(form.from).toISOString(),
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

it('预约撤销只带上独立选择的撤回时刻，不能把原始起点当成撤回时间', () => {
  const revokeAt = '2090-02-03T06:00';
  const form = {
    ...initialGrant(),
    ...grant,
    action: 'REVOKE',
    recordId: '44',
    revokeAt,
  };
  expect(directChange(panel, form)?.from).toBe(
    new Date(revokeAt).toISOString(),
  );
  expect(
    directChange(panel, { ...form, revokeAt: '2020-02-03T06:00' }),
  ).toBeUndefined();
});
