// 四类独立核对不使用正式审批的同意按钮。
import { expect, it } from 'vitest';

import { panelFor } from '../registry';
import {
  cardChecks,
  nameDecision,
  oldDecision,
  openingDecision,
  openingFields,
  reviewTarget,
} from '../reviews';

// 专用动作按后端定位，卡片不能跨代。
it('同名、银行卡、原号和在职名单独立登记', () => {
  for (const kind of ['NAME', 'CARD', 'OLD_STAFF', 'OPENING'])
    expect(panelFor('pending', { kind })?.review).toBe(true);
  expect(
    reviewTarget({ resultRef: '04', generation: 3, personId: '09' }),
  ).toEqual({ reviewId: '04', generation: 3, personId: '09' });
});

// 必须填写判断依据。
it('核对同名仅提交当前候选与版本', () => {
  const task = {
    candidateId: '002',
    reviewId: '03',
    version: '07',
    generation: 2,
  };
  expect(() => nameDecision(task, 'SAME', '  ')).toThrow();
  expect(nameDecision(task, 'DIFFERENT', '  已查验 ')).toEqual({
    candidateId: '002',
    reviewId: '03',
    expected: '07',
    generation: 2,
    verdict: 'DIFFERENT',
    reason: '已查验',
  });
});

// 核卡须真实回执、本人持有，疑义另外说明。
it('核卡读取不等于展示，误读须说明', () => {
  const hints = { CARD_NUMBER: 'DIFFERENCE', CARD_BANK: 'MATCH' };
  expect(
    cardChecks(hints, { shown: false, owner: true, explanation: '误读' }).ready,
  ).toBe(false);
  expect(
    cardChecks(hints, { shown: true, owner: false, explanation: '误读' }).ready,
  ).toBe(false);
  expect(
    cardChecks(hints, { shown: true, owner: true, explanation: '' }).ready,
  ).toBe(false);
  expect(
    cardChecks(hints, { shown: true, owner: true, explanation: '人工已查' }),
  ).toMatchObject({ ready: true, recognition: 'DIFFERENCE' });
});

// 原工号有四个独立确认，退补不夹带查看凭据。
it('核实原工号必须逐项确认且回传查看凭据', () => {
  const row = { version: '01', resultRef: '02' };
  const checks = { person: true, company: true, history: true, number: true };
  expect(() => oldDecision(row, 'CONFIRM', checks)).toThrow();
  expect(() =>
    oldDecision(row, 'CONFIRM', { ...checks, number: false }, 'read'),
  ).toThrow();
  expect(oldDecision(row, 'CONFIRM', checks, 'read')).toMatchObject({
    ...checks,
    readKey: 'read',
    revisionId: '02',
    expectedVersion: '01',
  });
  expect(oldDecision(row, 'RETURN', checks, 'read')).toEqual({
    revisionId: '02',
    expectedVersion: '01',
    decision: 'RETURN',
  });
});

// 逐人整组核对，不能把一个人的决定应用到下一组。
it('在职名单保留原卡号文本并按人组快照退回', () => {
  expect(
    openingFields({
      'bank.number': '000123',
      company: '999',
      companyName: '合成公司',
      salary: '123',
    }),
  ).toEqual({ bankNumber: '000123', company: '合成公司' });
  const group = { groupId: '03', snapshot: 's' };
  expect(openingDecision('001', group, 'RETURN', '待补')).toEqual({
    ...group,
    objectId: '001',
    decision: 'RETURN',
    returnReason: '待补',
  });
  expect(() => openingDecision('001', group, 'RETURN', '')).toThrow();
});
