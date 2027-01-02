// 接口约定 3.6 节的每个原因都要有说明和下一步，中英文齐全。
import { expect, it, vi } from 'vitest';

import en from '#/locales/langs/en-US/agent.json';
import zh from '#/locales/langs/zh-CN/agent.json';

import { agentNotice, outcomeLost, reasons } from '../notice';

// 用真实文案拼出结果，缺词条时返回空。
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));

it.each([
  ['AGENT_CODE_INVALID', '短码不对或已过期'],
  ['AGENT_CODE_LIMITED', '输错太多次'],
  ['AGENT_DISABLED', '没有开启'],
  ['AGENT_ENTRY_ONLY', '正式入职后才能用'],
  ['AGENT_SCOPE_CHANGED', '刚变过'],
  ['AGENT_INVALID', '提交的内容不符合要求'],
  ['AGENT_REQUEST_CONFLICT', '内容已变化'],
  // 数量和撤销。
  ['AGENT_TOKEN_LIMIT', '已经有 5 台'],
  ['AGENT_TOKEN_NOT_FOUND', '找不到'],
  ['AGENT_REASON_REQUIRED', '没有填写撤销原因'],
  // 系统公共的。
  ['ACCOUNT_FORBIDDEN', '没有用户管理权限'],
  ['ACCOUNT_NOT_FOUND', '找不到这个账号'],
  ['PLAT_UNAVAILABLE', '系统暂时不能用'],
])('%s 说明是「%s」，并写明下一步', (reason, text) => {
  const shown = agentNotice({ code: 400, message: '原文', reason });
  expect(shown.reason).toBe(reason);
  expect(shown.title).toContain(text);
  expect(shown.next).not.toBe('');
  expect(JSON.stringify(shown)).not.toContain('原文');
});

// 原因和词条两边都不能多、不能少。
it('中英文词条逐项对应，没有空文案，也没有没人用的原因', () => {
  const keys = (node: object, prefix = ''): string[] =>
    Object.entries(node).flatMap(([name, value]) =>
      typeof value === 'object'
        ? keys(value, `${prefix}${name}.`)
        : [`${prefix}${name}=${value ? 'ok' : 'empty'}`],
    );
  expect(keys(en).toSorted()).toEqual(keys(zh).toSorted());
  expect(keys(zh).filter((key) => key.endsWith('empty'))).toEqual([]);
  expect(keys(en).filter((key) => key.endsWith('empty'))).toEqual([]);
  expect(Object.keys(zh.reason).toSorted()).toEqual(reasons.toSorted());
  // 英文里不能混进中文。
  expect(JSON.stringify(en)).not.toMatch(/\p{Script=Han}/u);
});

it('没开启时说明找系统管理员', () => {
  expect(agentNotice({ reason: 'AGENT_DISABLED' }).next).toContain(
    '系统管理员',
  );
});

it.each([
  ['540', '请 9 分钟后再试。'],
  ['30', '请 30 秒后再试。'],
  // 没有给时间时不编造。
  [undefined, '请过一会儿再试。'],
])('输错太多次，等 %s 秒时写「%s」', (retryAfter, next) => {
  const error = { code: 429, reason: 'AGENT_CODE_LIMITED', retryAfter };
  expect(agentNotice(error).next).toBe(next);
});

it('同一个编号换了内容时，要本人重新确认一次', () => {
  const error = { code: 409, reason: 'AGENT_REQUEST_CONFLICT' };
  const shown = agentNotice(error);
  expect(`${shown.title}，${shown.next}`).toBe('内容已变化，请重新确认一次。');
  expect(shown.unsure).toBe(false);
});

// 网关也可能拒绝，那时没有原因码。
it('认不出原因时看网络状态，不显示服务器原文', () => {
  const at = (code: number) => agentNotice({ code, message: '10.0.0.1' });
  expect(at(429).reason).toBe('AGENT_CODE_LIMITED');
  expect(at(503).reason).toBe('PLAT_UNAVAILABLE');
  expect(at(502).reason).toBe('PLAT_UNAVAILABLE');
  expect(at(404).reason).toBe('UNKNOWN');
  expect(JSON.stringify(at(500))).not.toContain('10.0.0.1');
  // 请求没有到达服务器，或返回的不是 JSON。
  expect(agentNotice(undefined).reason).toBe('NETWORK');
  expect(agentNotice('<html>').reason).toBe('NETWORK');
  expect(agentNotice({ code: 'ERR_NETWORK' }).reason).toBe('NETWORK');
});

// 只有这几种不知道服务器办没办，其余都是明确拒绝。
it('分清明确拒绝和结果不明', () => {
  const unsure = (error: unknown) => agentNotice(error).unsure;
  for (const error of [undefined, { code: 502 }, { code: 500 }])
    expect(unsure(error)).toBe(true);
  for (const reason of ['AGENT_CODE_INVALID', 'AGENT_DISABLED'])
    expect(unsure({ code: 503, reason })).toBe(false);
  expect(unsure({ code: 400 })).toBe(false);
  expect(outcomeLost().next).toContain('AI 工具');
});

// 没有原因码时，页面只能看网络状态。
it('记下网络状态，供页面判断有没有权限', () => {
  expect(agentNotice({ code: 403 }).status).toBe(403);
  expect(agentNotice({ code: 'ERR_NETWORK' }).status).toBeUndefined();
});
