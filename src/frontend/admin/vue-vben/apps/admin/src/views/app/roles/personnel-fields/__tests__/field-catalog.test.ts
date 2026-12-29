// 获权公司目录和逐格允许值只来自后端，不回传展示元数据。
import { expect, it, vi } from 'vitest';

import { allowedCellStates, readFieldCatalog } from '../field-catalog';

it('首次目录读取只传 catalogOnly 并保留公司门店中文名', async () => {
  const api = { ReadFieldMatrix: vi.fn() };
  const companies = [
    {
      companyKey: 'company',
      name: '合成公司',
      stores: [{ orgId: 8, name: '合成门店' }],
    },
  ];
  api.ReadFieldMatrix.mockResolvedValue({ companies });
  const result = await readFieldCatalog(api as never);
  expect(api.ReadFieldMatrix).toHaveBeenCalledWith({ catalogOnly: true });
  expect(result).toEqual(companies);
});

it('允许子集和禁改原因按职责资料精确匹配', () => {
  const permissions = [
    {
      duty: 'operator',
      field: 'name',
      editable: true,
      allowed: ['none', 'read'],
      reason: '',
    },
    {
      duty: 'operator',
      field: 'phone',
      editable: true,
      allowed: ['none', 'read', 'write'],
      reason: '',
    },
  ];
  expect(allowedCellStates(permissions, 'operator', 'name')).toEqual([
    'none',
    'read',
  ]);
  expect(allowedCellStates(permissions, 'operator', 'phone')).toContain(
    'write',
  );
  expect(allowedCellStates(permissions, 'operator', 'missing')).toEqual([]);
});
