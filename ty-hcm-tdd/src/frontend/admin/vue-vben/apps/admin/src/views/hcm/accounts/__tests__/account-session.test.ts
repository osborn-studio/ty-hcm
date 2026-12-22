// 只保留已展示的确认内容，重试不能夹带账号草稿或证明文件。
import { expect, it } from 'vitest';

import {
  freezeAccount,
  normalizeFilter,
  stillCurrent,
} from '../account-session';

// 提交请求必须与预览时的目标、动作及原始请求键一致。
it('冻结预览且允许用同一请求键重试，确认对象不携带口令或人员键', () => {
  const intent = {
    action: 'CREATE',
    id: 0,
    password: crypto.randomUUID(),
    requestKey: crypto.randomUUID(),
    personKey: 'no',
  };
  const impact = {
    action: 'CREATE',
    ticket: crypto.randomUUID(),
    guardVersion: '9007199254740993',
  };
  const review = freezeAccount(intent, impact, 10);
  expect(review?.command).toEqual({
    action: intent.action,
    id: 0,
    requestKey: intent.requestKey,
    ticket: impact.ticket,
  });
  expect(Object.isFrozen(review?.command)).toBe(true);
  intent.id = 2;
  expect(review?.command.id).toBe(0);
  expect(stillCurrent(review, 600_009)).toBe(true);
  expect(stillCurrent(review, 600_010)).toBe(false);
});

// 无效、错配或异常响应不得开启确认。
it('错配动作、缺失票据或缺失企业配置版本不允许确认', () => {
  const intent = { action: 'DISABLE', id: 8, requestKey: crypto.randomUUID() };
  const impact = {
    action: 'DISABLE',
    ticket: crypto.randomUUID(),
    guardVersion: '1',
  };
  expect(
    freezeAccount(intent, { ...impact, action: 'ENABLE' }),
  ).toBeUndefined();
  expect(
    freezeAccount(intent, { ...impact, guardVersion: '0' }),
  ).toBeUndefined();
  expect(freezeAccount(intent, { ...impact, ticket: '' })).toBeUndefined();
  expect(stillCurrent(undefined)).toBe(false);
});

// 仅向获权目录传入公开条件。
it('条件清理后保留状态和角色，拒绝夹带身份和权限', () => {
  const f = normalizeFilter({
    query: ' 甲 ',
    status: 'DISABLED',
    roleId: 7,
    tenantId: 9,
    bookId: '88',
    admin: true,
  });
  expect(f).toEqual({ query: '甲', status: 'DISABLED', roleId: 7 });
  expect(normalizeFilter({ query: 12, status: 'x', roleId: 0 })).toEqual({
    query: undefined,
    status: undefined,
    roleId: undefined,
  });
});
