// 分配草稿与服务端目录解耦，保留版本和各事项的完整条件。
import type { HcmAllocationView } from '#/api';

import { expect, it, vi } from 'vitest';

import {
  editScope,
  eligible,
  makeRequest,
  reviewScope,
  selectable,
} from '../scope-form';

/** 账号关联两个事项，共用一店但互不授权。 */
function current() {
  return {
    assigned: true,
    roleId: 5,
    userId: 8,
    guardVersion: '9007199254740995',
    sourceVersion: 'v1',
    until: '2097-01-01T12:00:00Z',
    items: ['read', 'review'].map((id) => ({
      id,
      usable: true,
      until: '2098-01-01T00:00:00Z',
      limit: ['a'],
      selected: ['a'],
      objects: [{ id: 'a' }, { id: 'b' }],
    })),
  } as HcmAllocationView;
}
// 只信任服务端的角色和启用状态。
it('过滤系统管理员、草稿和非正常账号', () => {
  expect(eligible({ state: 'ENABLED', code: 'platform:admin', id: 1 })).toBe(
    false,
  );
  expect(eligible({ state: 'ENABLED', code: 'hcm:hr', id: 2 })).toBe(true);
  expect(eligible({ state: 'DRAFT', code: 'custom', id: 4 })).toBe(false);
  expect(selectable({ id: 1, status: 'NORMAL', personKey: '' })).toBe(false);
  expect(selectable({ id: 1, status: 'DISABLED', personKey: 'a' })).toBe(false);
  expect(selectable({ id: 3, status: 'NORMAL', personKey: 'a' })).toBe(true);
});
// 空范围合法且不继承原选择。
it('单撤一个事项和清空全部范围均不修改快照', () => {
  const v = current();
  const d = editScope(v);
  d.reason = ' 调整 ';
  required(d.groups[0]).ids = [];
  const result = makeRequest(v, d, 'ASSIGN');
  expect(result.input?.choices?.map((x) => x.itemId)).toEqual(['review']);
  expect(result.input?.guardVersion).toBe(v.guardVersion);
  expect(v.items?.[0]?.selected).toEqual(['a']);
  required(d.groups[1]).ids = [];
  expect(makeRequest(v, d, 'ASSIGN').input?.choices).toEqual([]);
});
// 校验账号范围、截止和日期。
it('拒绝空白原因、越上限对象以及无效日期', () => {
  const v = current();
  const d = editScope(v);
  expect(makeRequest(v, d, 'ASSIGN').error).toBe('reasonError');
  d.reason = '调店';
  required(d.groups[0]).ids = ['b'];
  expect(makeRequest(v, d, 'ASSIGN').error).toBe('outside');
  required(d.groups[0]).ids = ['a'];
  required(d.groups[0]).dateFrom = '2027-03-10';
  expect(makeRequest(v, d, 'ASSIGN').error).toBe('datesError');
  required(d.groups[0]).dateTo = '2027-01-01';
  expect(makeRequest(v, d, 'ASSIGN').error).toBe('datesError');
  required(d.groups[0]).dateTo = '2027-03-10';
  d.until = '2099-01-01T10:00';
  expect(makeRequest(v, d, 'ASSIGN').error).toBe('outside');
});
// 预约不容许过去的时间，立即生效则不受浏览器调用间隔影响。
it('拒绝刚过去的预约，留空仍可立即生效', () => {
  const v = current();
  const d = editScope(v);
  d.reason = '预约变更';
  d.from = '2028-01-01T12:00:00';
  const clock = vi.spyOn(Date, 'now').mockReturnValue(Date.parse(d.from) + 1);
  try {
    expect(makeRequest(v, d, 'ASSIGN').error).toBe('timeError');
    d.from = '';
    expect(makeRequest(v, d, 'ASSIGN').input?.action).toBe('ASSIGN');
  } finally {
    clock.mockRestore();
  }
});
// 上限只变更所选事项，撤销不携带范围字段。
it('上限允许扩充核准叶节点，撤销采用原角色编号', () => {
  const v = current();
  const d = editScope(v);
  d.reason = '调整上限';
  required(d.groups[0]).ids = ['b'];
  expect(
    makeRequest({ ...v, userId: 0 }, d, 'LIMIT').input?.choices?.[0]?.objectIds,
  ).toEqual(['b']);
  const req = required(makeRequest(v, d, 'REVOKE').input);
  expect(req.choices).toBeUndefined();
  expect(req.until).toBeUndefined();
  expect(req.roleId).toBe(5);
});
// 确认内容仅取冻结请求，不能复制原表单。
it('缺少票据或版本不一不得确认', () => {
  const v = current();
  const d = editScope(v);
  d.reason = '确认';
  const req = required(makeRequest(v, d, 'ASSIGN').input);
  expect(reviewScope(req, { guardVersion: '1', ticket: 'a' })).toBeUndefined();
  expect(reviewScope(req, { guardVersion: v.guardVersion })).toBeUndefined();
  const review = reviewScope(req, {
    guardVersion: v.guardVersion,
    ticket: 'review',
  });
  expect(Object.keys(required(review).command).sort()).toEqual([
    'action',
    'requestKey',
    'roleId',
    'ticket',
    'userId',
  ]);
  expect(review?.command.requestKey).toBe(req.requestKey);
});

/** 测试前置条件缺失时单独报错。 */
function required<T>(value: T | undefined): T {
  if (value === undefined) throw new Error('缺少预期的选择项或预览');
  return value;
}
