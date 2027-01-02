// 校验原文只属于发起的标签页，用一次就删。
import { beforeEach, expect, it } from 'vitest';

import { createProof, dropAttempt, keepAttempt, takeAttempt } from '../attempt';

// 虚构的一次登录。
const sample = { state: 'state-1', target: '/app/x', verifier: 'proof-1' };
beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
});

it('按 S256 计算摘要，与标准附录的例子一致', async () => {
  const proof = await createProof(
    'dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk',
  );
  expect(proof.challenge).toBe('E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM');
});

it('每次生成不同的原文，长度符合后端要求', async () => {
  const [one, two] = await Promise.all([createProof(), createProof()]);
  expect(one.verifier).not.toBe(two.verifier);
  // 32 字节随机数编码后是 43 位，只含可放进请求的字符。
  for (const value of [one.verifier, one.challenge])
    expect(value).toMatch(/^[\w-]{43}$/);
});

it('只放在当前标签页，取出后删除', () => {
  keepAttempt(sample);
  expect(JSON.stringify(localStorage)).not.toMatch(/state-1|proof-1/);
  expect(takeAttempt('state-1')).toEqual(sample);
  // 第二次取不到，不能重复使用。
  expect(takeAttempt('state-1')).toBeUndefined();
  expect(sessionStorage.length).toBe(0);
});

it.each(['', 'state-2'])('校验值是 %j 时不放行，并删除原文', (state) => {
  keepAttempt(sample);
  expect(takeAttempt(state)).toBeUndefined();
  expect(sessionStorage.length).toBe(0);
});

it('没有记录、内容损坏或缺少原文时都不放行', () => {
  expect(takeAttempt('state-1')).toBeUndefined();
  keepAttempt(sample);
  const key = sessionStorage.key(0) ?? '';
  // 损坏的内容也要删掉。
  // 每种损坏都试一遍。
  for (const text of ['{', '{"state":"state-1"}', 'null']) {
    sessionStorage.setItem(key, text);
    expect(takeAttempt('state-1')).toBeUndefined();
    expect(sessionStorage.length).toBe(0);
  }
});

// 本标签页的存储也可能被改过。
it('取出时再核对一次要回到的页面', () => {
  keepAttempt({ ...sample, target: '//evil.example.test' });
  expect(takeAttempt('state-1')?.target).toBeUndefined();
});

it('回到登录页时清掉没有用完的原文', () => {
  keepAttempt(sample);
  dropAttempt();
  expect(sessionStorage.length).toBe(0);
});
