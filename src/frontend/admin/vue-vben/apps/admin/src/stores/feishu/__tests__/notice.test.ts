// 后端每个原因码都要有说明和下一步，中英文齐全。
import { expect, it, vi } from 'vitest';

import en from '#/locales/langs/en-US/feishu.json';
import zh from '#/locales/langs/zh-CN/feishu.json';

import { feishuNotice, FeishuStop, limitText, reasons } from '../notice';

// 用真实文案拼出结果，缺词条时返回空。
vi.mock('@vben/locales', () => import('./words'));

// 任务要求覆盖的全部原因码，以接口契约为准。
const server = [
  'FEISHU_DISABLED',
  'FEISHU_INVALID',
  'FEISHU_STATE_INVALID',
  // 登录码和人员状态。
  'FEISHU_CODE_EXPIRED',
  'FEISHU_TENANT_MISMATCH',
  // 人员和账号状态。
  'FEISHU_NO_ACCESS',
  'FEISHU_USER_SUSPENDED',
  'FEISHU_ACCOUNT_UNAVAILABLE',
  'FEISHU_TICKET_INVALID',
  'FEISHU_BIND_REFUSED',
  'FEISHU_PASSWORD_WRONG',
  // 占用、变化和繁忙。
  'FEISHU_ALREADY_BOUND',
  'FEISHU_ACCOUNT_BOUND',
  // 解绑时才会出现的。
  'FEISHU_NOT_BOUND',
  'FEISHU_LINK_CHANGED',
  'FEISHU_BUSY',
  'FEISHU_UNAVAILABLE',
  'FEISHU_REASON_REQUIRED',
  'LOGIN_TOO_FREQUENT',
  // 系统公共的。
  'ACCOUNT_FORBIDDEN',
  'ACCOUNT_NOT_FOUND',
  'PLAT_UNAVAILABLE',
];

it.each(server)('%s 有说明和下一步', (reason) => {
  const shown = feishuNotice({ code: 403, message: '原文', reason });
  expect(shown.reason).toBe(reason);
  expect(shown.title).not.toBe('');
  expect(shown.next).not.toBe('');
  // 认得的原因码不能落到通用提示上。
  expect(shown.title).not.toBe(zh.reason.UNKNOWN.title);
});

it('中英文词条逐项对应，没有空文案', () => {
  const keys = (node: object, prefix = ''): string[] =>
    Object.entries(node).flatMap(([name, value]) =>
      typeof value === 'object'
        ? keys(value, `${prefix}${name}.`)
        : [`${prefix}${name}=${value ? 'ok' : 'empty'}`],
    );
  expect(keys(en).toSorted()).toEqual(keys(zh).toSorted());
  expect(keys(zh).filter((key) => key.endsWith('empty'))).toEqual([]);
  // 代码里列的原因与词条一致，不留没人用的文案。
  expect(Object.keys(zh.reason).toSorted()).toEqual(reasons.toSorted());
});

it.each([
  ['30', '30 秒'],
  ['61', '2 分钟'],
  ['900', '15 分钟'],
])('受限 %s 秒时写明等 %s', (retryAfter, text) => {
  const error = { code: 429, reason: 'LOGIN_TOO_FREQUENT', retryAfter };
  expect(feishuNotice(error).next).toBe(`请 ${text}后再试。`);
  expect(limitText(error)).toBe(`操作太频繁。请 ${text}后再试。`);
});

it('没有给等待时间时不编造', () => {
  const error = { code: 429, reason: 'LOGIN_TOO_FREQUENT' };
  expect(feishuNotice(error).next).not.toMatch(/\d|NaN|undefined/);
  // 其他错误不受影响，由原来的流程处理。
  expect(limitText({ code: 401, reason: 'X' })).toBeUndefined();
});

it('绑定页口令不对时写明剩余次数，用完时要求重新打开', () => {
  const refused = (attempts: string) =>
    feishuNotice({ metadata: { attempts }, reason: 'FEISHU_BIND_REFUSED' });
  expect(refused('3')).toMatchObject({ attempts: 3 });
  expect(refused('3').next).toContain('3');
  expect(refused('0').reason).toBe('ATTEMPTS_USED');
});

it('不认识的错误不显示服务器原文，连不上时说明网络问题', () => {
  const unknown = feishuNotice({ message: 'dial tcp 10.0.0.1', reason: 'NEW' });
  expect(unknown.reason).toBe('UNKNOWN');
  expect(JSON.stringify(unknown)).not.toContain('10.0.0.1');
  // 请求没有到达服务器时没有响应正文。
  expect(feishuNotice(undefined).reason).toBe('NETWORK');
  expect(feishuNotice(new FeishuStop('CANCELLED')).reason).toBe('CANCELLED');
});
