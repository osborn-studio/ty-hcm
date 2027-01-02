// 图 40 只从本次名册重读获权资料，并核验版本和缺项。
import { expect, it, vi } from 'vitest';

import { changeInput } from '../change';
import { loadBasis, materialInput, saveChange } from '../flow';

// 虚构员工只保留允许的字段。
const row = {
  personId: '007',
  fields: { name: '示例甲', 'bank.missing': 'true' },
  masked: { 'bank.number': '0001' },
  actions: ['requestCard'],
};
const read = vi.fn(async () => ({
  basis: 'new',
  personId: '007',
  pending: true,
}));

// 已缺失卡号不能回填，待核期间不得再次办理。
it('依据当前人员和字段读取，待补卡不沿用旧值', async () => {
  const api = { ReadCardBasis: read, ReadProfileBasis: vi.fn() };
  const target = await loadBasis(api, row, 'CARD', '2026-12-28');
  expect(read).toHaveBeenCalledWith({ personId: '007' });
  expect(target).toMatchObject({ missing: true, pending: true, basis: 'new' });
  expect(target.tail).toBeUndefined();
  expect(JSON.stringify(target)).not.toContain('0001');
});

// 遮住的样子只用来对照，不能进申请。
it.each([
  ['CARD', 'bank.number', { number: '000000000009', bank: '示例银行' }],
  [
    'ID',
    'identity.number',
    { kind: 'PASSPORT', value: 'TEST0009', expiry: '2031-01-01' },
  ],
] as const)('%s 旧号码只有后四位，申请里不带', async (field, key, form) => {
  const basis = async () => ({ basis: 'v1', personId: '007' });
  const api = { ReadCardBasis: basis, ReadProfileBasis: basis };
  const person = {
    ...row,
    fields: { name: '示例甲' },
    masked: { [key]: '5678' },
  };
  const target = await loadBasis(api, person, field);
  expect(target.tail).toBe('5678');
  const proof = { assetId: '1', assetEdition: '1' };
  const assets = { BANK_CARD: proof, PROOF: proof };
  const body = changeInput(field, target, { ...form, reason: '更换' }, assets);
  expect(body).toMatchObject(form);
  expect(JSON.stringify(body)).not.toMatch(/5678|•|\*/);
  // 混在原字段里的完整号码不采用。
  const old = { ...person, fields: { name: '示例甲', [key]: 'FULL0001' } };
  const again = await loadBasis(api, { ...old, masked: {} }, field);
  expect(JSON.stringify(again)).not.toContain('FULL0001');
  expect(again.tail).toBeUndefined();
});

// 分阶段和重传保留材料调用的请求号。
// 材料开始阶段。
const part = {
  phase: 'BEGIN' as const,
  requestId: crypto.randomUUID(),
  size: '4',
  digest: 'digest',
  extension: 'png',
};

it('归单使用相应资料用途、当前依据和下一版', () => {
  const target = { personId: '007', basis: 'version' };
  expect(
    materialInput(
      target,
      { field: 'CARD', category: 'BANK_CARD', edition: '0008' },
      part,
    ),
  ).toEqual({
    ...part,
    ...target,
    purpose: 'CARD',
    category: 'BANK_CARD',
    edition: '9',
    sequence: 1,
  });
});

// 业务调用各自只收一种载荷。
// 模拟三种独立办理入口。
const api = {
  ChangeProfilePhone: vi.fn(),
  ChangeProfileIdentity: vi.fn(),
  SubmitCard: vi.fn(),
};
const input = {
  requestId: 'once',
  personId: '007',
  basis: 'v',
  reason: '本人申请',
};

it('姓名、卡和手机号分别送审、送核和保存', async () => {
  await saveChange(api, { ...input, phone: '10000000001', region: '86' });
  await saveChange(api, { ...input, field: 'NAME', value: '示例乙' });
  await saveChange(api, {
    ...input,
    number: '000000000001',
    bank: '示例银行',
    holder: '示例乙',
  });
  expect(api.ChangeProfilePhone).toHaveBeenCalledTimes(1);
  expect(api.ChangeProfileIdentity).toHaveBeenCalledWith({
    ...input,
    field: 'NAME',
    value: '示例乙',
  });
  expect(api.SubmitCard).toHaveBeenCalledTimes(1);
});

// 重新打开只恢复本次业务允许的材料，不保留照片内容。
const materials = [
  {
    category: 'BANK_CARD',
    sequence: 1,
    edition: '90071992547409933',
    assetId: '001',
  },
  { category: 'PROOF', sequence: 1, edition: '1', assetId: 'other' },
];

it('补齐材料时从获权依据取现版，替换继续递增版本', async () => {
  const api = {
    ReadCardBasis: vi.fn(async () => ({
      personId: '007',
      basis: 'version',
      materials,
    })),
    ReadProfileBasis: vi.fn(),
  };
  const target = await loadBasis(api, row, 'CARD');
  expect(target.assets).toEqual({
    BANK_CARD: { assetId: '001', assetEdition: '90071992547409933' },
  });
  const slot = {
    field: 'CARD' as const,
    category: 'BANK_CARD',
    edition: target.assets.BANK_CARD?.assetEdition,
  };
  expect(materialInput(target, slot, part).edition).toBe('90071992547409934');
});

// 不可把另一项更正的归单证明套到本次证件申请。
it('依据中的字段与本次申请不符时要求重新读取', async () => {
  const api = {
    ReadCardBasis: vi.fn(),
    ReadProfileBasis: vi.fn(async () => ({
      field: 'NAME',
      personId: '007',
      basis: 'wrong',
      materials,
    })),
  };
  await expect(loadBasis(api, row, 'ID')).rejects.toMatchObject({ code: 409 });
});
