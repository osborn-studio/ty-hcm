// 图 40 只从本次名册重读获权资料，并核验版本和缺项。
import { expect, it, vi } from 'vitest';

import { loadBasis, materialInput, saveChange } from '../flow';

// 虚构员工只保留允许的字段。
const row = {
  personId: '007',
  fields: { name: '示例甲', 'bank.missing': 'true', 'bank.number': '0001' },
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
  expect(target.number).toBeUndefined();
  expect(JSON.stringify(target)).not.toContain('0001');
});

// 分阶段和重传保留材料调用的请求号。
it('归单使用相应资料用途、当前依据和下一版', () => {
  const part = {
    phase: 'BEGIN' as const,
    requestId: 'file',
    size: '4',
    digest: 'digest',
    extension: 'png',
  };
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
it('姓名、卡和手机号分别送审、送核和保存', async () => {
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
