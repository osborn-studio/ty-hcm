// 左侧只使用当前目录返回的有效总部和门店，不补造组织。
import { expect, it } from 'vitest';

import { storeOptions } from '../field-directory';

it('总部和门店保留中文名称，无效或其他组织不进入范围树', () => {
  const rows = [
    { id: 1, name: '总部', type: 'HEADQUARTERS', status: 'ON' },
    { id: 2, name: '甲店', type: 'STORE', status: 'ON' },
    { id: 3, name: '停用店', type: 'STORE', status: 'OFF' },
    { id: 4, name: '部门', type: 'DEPARTMENT', status: 'ON' },
    { id: 5, name: '', type: 'STORE', status: 'ON' },
  ];
  expect(storeOptions(rows)).toEqual([
    { orgId: 1, name: '总部' },
    { orgId: 2, name: '甲店' },
  ]);
});
