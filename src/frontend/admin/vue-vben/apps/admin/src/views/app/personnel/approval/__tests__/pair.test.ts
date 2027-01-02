// 双档终审必须逐份核实，不能沿用经办人的确认。
import { expect, it, vi } from 'vitest';

import { pairReady, reviewPair, splitCard } from '../pair';

// 只核一边或缺一侧回执都不允许批准。
it('逐份核对，缺证件时补登记资料、经历及证明', () => {
  const left = { verified: true, correct: true };
  const item = {
    fromUse: 'AVAILABLE',
    toUse: 'AVAILABLE',
    basis: 'b',
    fromReceipt: 'a',
    toReceipt: 'b',
    from: left,
    to: { ...left },
  };
  expect(pairReady(item)).toBe(true);
  expect(pairReady({ ...item, toReceipt: '' })).toBe(false);
  expect(pairReady({ ...item, to: { verified: false } })).toBe(false);
  expect(pairReady({ ...item, toUse: 'NEVER' })).toBe(false);
  const confirmed = { ...left, history: true, register: true };
  expect(
    pairReady({
      ...item,
      from: confirmed,
      to: confirmed,
      toUse: 'NEVER',
      temporaryNumber: '000',
      documentKind: 'CN_ID',
    }),
  ).toBe(true);
});

// 不复用经办凭据，拆回不重选号码。
it('合并审批的预览和保存绑定原始逐条清单、双侧回执和独立批准号', async () => {
  const api = vi.fn().mockResolvedValue({ proof: 'proof' });
  const row = {
    caseId: '01',
    revision: 1,
    version: '03',
    generation: 4,
    actions: ['APPROVE'],
  };
  const side = { verified: true, correct: true };
  const data = {
    fromUse: 'AVAILABLE',
    toUse: 'AVAILABLE',
    from: side,
    to: side,
    fromReceipt: 'a',
    toReceipt: 'b',
    basis: 'summary',
    selected: 'FROM',
    items: [],
  };
  await reviewPair(api, row, data, 'request');
  expect(api).toHaveBeenCalledTimes(2);
  expect(api.mock.calls[0]?.[0].action).not.toHaveProperty('requestId');
  expect(api.mock.calls[1]?.[0]).toMatchObject({
    action: { action: 'APPROVE', requestId: 'request', proof: 'proof' },
    fromReceipt: 'a',
    toReceipt: 'b',
    selected: 'FROM',
    items: [],
  });
  expect(api.mock.calls[1]?.[0]).not.toHaveProperty('fromUse');
});

// 换过工资卡再拆开，审批人按永久档案号看到本侧将用哪张。
it('拆回只按本侧档案号取用卡结论，没换过卡时不显示', () => {
  const card = { category: 'CARD', reference: 'NEW', recipient: 'P1' };
  const items = [card, { ...card, reference: 'MISSING', recipient: 'P2' }].map(
    (item) => ({ ...item, name: '合成姓名' }),
  );
  const pair = { from: {}, to: {}, items } as Parameters<typeof splitCard>[0];
  expect(splitCard(pair, 'P1')).toBe('NEW');
  expect(splitCard(pair, 'P2')).toBe('MISSING');
  expect(splitCard(pair)).toBeUndefined();
  expect(splitCard({ ...pair, items: [] }, 'P1')).toBeUndefined();
});
