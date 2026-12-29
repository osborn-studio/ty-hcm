// 核验规则只使用虚构的槽位、代次和说明。
import { describe, expect, it } from 'vitest';

import { classify, decide, eligible, evidence, summarize } from '../decision';

const face = {
  canReturn: true,
  item: 'name',
  state: 'PENDING',
  generation: 3,
  recognitionHint: 'MATCH',
};
const card = { ...face, item: 'bank.holder' };
const pass = { choice: 'pass' as const };
const shown = { ID_FRONT: '正面', ID_BACK: '背面', BANK_CARD: '卡片' };

describe('逐项人工决定', () => {
  it('照片没真正展示不能通过，证件两面缺一不可', () => {
    expect(eligible(face, {}, {})).toBe(false);
    expect(eligible(face, {}, shown)).toBe(true);
    const photo = { ...face, item: 'identity.photo' };
    expect(eligible(photo, {}, { ID_FRONT: '正面' })).toBe(false);
    expect(eligible(photo, {}, shown)).toBe(true);
    expect(evidence(photo, { ID_BOTH: '双面' })).toBe('双面');
    expect(evidence(face, { ID_INFO: '护照' })).toBe('护照');
  });
  it('有一项退回就拦住审批，原因去空格，已经通过的保留', () => {
    const back = { choice: 'return' as const, note: '  ' };
    expect(decide(face, back, shown)).toBeUndefined();
    back.note = ' 请核对姓名 ';
    expect(decide(face, back, shown)).toMatchObject({
      pass: false,
      explanation: '请核对姓名',
      readKey: '正面',
    });
    const items = [face, { ...card, state: 'PASSED' }];
    expect(summarize(items, { name: back }, shown)).toMatchObject({
      submit: false,
      returns: 1,
    });
    expect(summarize(items, { name: pass }, shown)).toMatchObject({
      submit: true,
      returns: 0,
    });
    expect(summarize([], {}, shown).submit).toBe(false);
  });
  it('真实他人卡只能退回，误读须确认并写明原因', () => {
    const row = { ...card, recognitionHint: 'DIFFERENCE' };
    const other = { ...pass, owner: 'other' as const, note: '请换本人卡' };
    expect(eligible(row, other, shown)).toBe(false);
    expect(decide(row, other, shown)).toBeUndefined();
    expect(decide(row, { ...other, choice: 'return' }, shown)).toMatchObject({
      otherOwner: true,
      pass: false,
    });
    expect(decide(row, { ...pass, owner: 'self' }, shown)).toBeUndefined();
    expect(
      decide(
        row,
        { ...pass, owner: 'self', note: '已向本人核对，识别错误' },
        shown,
      ),
    ).toMatchObject({ ownerConfirmed: true, pass: true });
  });
  it('无印名卡须核实本人并说明核实方式', () => {
    const row = { ...card, recognitionHint: 'UNNAMED' };
    expect(decide(row, { ...pass, note: '本人卡' }, shown)).toBeUndefined();
    expect(decide(row, { ...pass, owner: 'self' }, shown)).toBeUndefined();
    expect(
      decide(row, { ...pass, owner: 'self', note: '与本人当面核实' }, shown),
    ).toMatchObject({ ownerConfirmed: true });
  });
  it('有效期必须明确选择，过期需说明，不能把否漏掉', () => {
    const row = { ...face, item: 'identity.expiry' };
    expect(decide(row, pass, shown)).toBeUndefined();
    expect(decide(row, { ...pass, expired: true }, shown)).toBeUndefined();
    expect(
      decide(row, { ...pass, expired: true, note: '正在补办' }, shown),
    ).toMatchObject({ expired: true, readKey: '背面' });
    expect(decide(row, { ...pass, expired: false }, shown)).toMatchObject({
      expired: false,
    });
    expect(decide(face, pass, shown)).not.toHaveProperty('expired');
  });
  it.each(['BLURRED', 'DIFFERENCE', 'EXPIRED'])(
    '%s 疑项前置并强制填写人工依据',
    (recognitionHint) => {
      const row = { ...face, item: 'identity.number', recognitionHint };
      expect(classify([face, row, { ...card, state: 'PASSED' }])).toMatchObject(
        {
          pending: [row, face],
          passed: [card.item].map((item) => ({ item })),
          issues: 1,
        },
      );
      expect(decide(row, pass, shown)).toBeUndefined();
      expect(
        decide(row, { ...pass, note: '现场核对原件' }, shown),
      ).toMatchObject({ pass: true });
    },
  );
  it.each(['MANUAL', 'PENDING', 'UNAVAILABLE'])(
    '%s 仍可人工核实，代次按原值发送',
    (recognitionHint) => {
      expect(decide({ ...face, recognitionHint }, pass, shown)).toMatchObject({
        item: 'name',
        generation: 3,
        pass: true,
        verified: true,
      });
    },
  );
  it('电话须说明，选交材料有原件则须打开', () => {
    const phone = { ...face, item: 'phone' };
    expect(decide(phone, pass, {})).toBeUndefined();
    expect(decide(phone, { ...pass, note: '已回电核实' }, {})).toMatchObject({
      pass: true,
    });
    const form = { ...face, item: 'registration' };
    expect(eligible(form, {}, { REGISTRATION: '' })).toBe(false);
    expect(decide(form, pass, { REGISTRATION: '登记表' })).toMatchObject({
      readKey: '登记表',
    });
  });
});

it('已通过结论不能重新通过，获准退回仍需本次照片和原因', () => {
  const kept = { ...face, state: 'PASSED', canReturn: true };
  const back = { choice: 'return' as const, note: '请本人核对' };
  expect(decide(kept, pass, shown)).toBeUndefined();
  expect(decide(kept, back, {})).toBeUndefined();
  expect(decide(kept, { ...back, note: '  ' }, shown)).toBeUndefined();
  expect(decide({ ...kept, canReturn: false }, back, shown)).toBeUndefined();
  expect(decide(kept, back, shown)).toMatchObject({
    pass: false,
    readKey: '正面',
  });
});

it('普通待核项缺少退补标记时仍可核验，但不可退回', () => {
  const back = { choice: 'return' as const, note: '请重新填写' };
  const pending = { ...face, canReturn: undefined };
  expect(decide(pending, pass, shown)?.pass).toBe(true);
  expect(decide(pending, back, shown)).toBeUndefined();
});
