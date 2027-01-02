// 保存被退回后逐项说清哪里不对。规则照后台已有的核对，不在保存前另加一道拦截。
import { expect, it, vi } from 'vitest';

import { entryMistakes } from '../mistakes';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));

// 虚构地区的合成证件号，校验位已按规则算好。
const identity = '990000200002290801';
const allowed = [
  'name',
  'phone',
  'identity.kind',
  'identity.number',
  'bank.name',
  'bank.number',
];
const right = {
  name: '虚构甲',
  phone: '13900000079',
  'identity.kind': 'CN_ID',
  'identity.number': identity.slice(0, 17) + check(identity.slice(0, 17)),
  'bank.name': '虚构银行',
  'bank.number': '0000 1234 5757',
};

// 按公开的校验办法算出最后一位。
function check(body: string) {
  const weights = [7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2];
  const sum = weights.reduce((total, w, i) => total + w * Number(body[i]), 0);
  return '10X98765432'.charAt(sum % 11);
}

// 只改一项，其余保持正确。
function wrong(changes: Record<string, string>) {
  return entryMistakes({ values: { ...right, ...changes }, allowed });
}

it('填得都对时没有提示，卡号里的空格和手机号里的横线不算错', () => {
  expect(wrong({})).toEqual({});
  expect(wrong({ phone: '139-0000-0079' })).toEqual({});
});

it.each([
  ['phone', '一三九', 'osMine.phoneDigits'],
  ['phone', '123', 'osMine.phoneLength'],
  ['identity.number', '99000020000229', 'osMine.identityLength:14'],
  ['identity.number', `${right['identity.number']} `, 'osMine.identitySpace'],
  ['identity.number', '9900002000022908AX', 'osMine.identityFormat'],
  ['identity.number', '990000200013320801', 'osMine.identityCheck'],
  ['bank.number', '6222-0000', 'osMine.bankDigits'],
  ['bank.number', '00001234', 'osMine.bankLength:8'],
  ['bank.name', '行'.repeat(61), 'osMine.bankNameLong'],
  ['name', '名'.repeat(121), 'osMine.nameLong'],
])('%s 填成不合规的内容时说清怎么改', (key, value, message) => {
  expect(wrong({ [key]: value })).toEqual({ [key]: message });
});

it('成对的内容只填一半时，提示落在空着的那一项', () => {
  expect(wrong({ 'bank.name': '' })).toEqual({
    'bank.name': 'osMine.pair:myEntry.bank_number',
  });
  expect(wrong({ 'identity.kind': '' })).toEqual({
    'identity.kind': 'osMine.pair:myEntry.identity_number',
  });
});

// 本地看不出问题时，只提示有可能的两处，不说其他项有错。
it('本地查不出时提示区号和其他证件，仍查不出就不猜', () => {
  expect(wrong({ phone: '+8613900000079' })).toEqual({
    phone: 'osMine.phoneRegion',
  });
  expect(
    wrong({ 'identity.kind': 'PASSPORT', 'identity.number': 'E0000001' }),
  ).toEqual({ 'identity.number': 'osMine.identityOther' });
});

it('不能改的内容不提示，提示里不带填写的原文', () => {
  const values = { ...right, phone: '123', 'bank.number': '00001234' };
  const result = entryMistakes({ values, allowed: ['phone'] });
  expect(Object.keys(result)).toEqual(['phone']);
  expect(JSON.stringify(result)).not.toContain('123"');
});

// 已存的内容通过过核对，不能拿来解释这次没通过。
it('没改过的手机号带区号时不猜是它的问题', () => {
  const values = { ...right, phone: '+8613900000079' };
  expect(entryMistakes({ values, allowed: ['phone'] }, values)).toEqual({});
});
