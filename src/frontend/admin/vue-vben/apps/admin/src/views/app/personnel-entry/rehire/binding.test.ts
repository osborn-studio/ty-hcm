// 重新入职只能关联本人已核登记，旧信息不当作新岗位安排。
import { expect, it, vi } from 'vitest';

import { readFormer, verifiedBinding } from './binding';

// 以花名册一次性原查询定位，过期定位不能降级为新员工发起。
// 合成快照
const query = { key: '原行', day: '2026-12-01', snapshot: '旧快照' };
it('从已离职快照重读本人，原资料期限用公司当日，不用查询日', async () => {
  const row = {
    key: '原行',
    fields: {
      name: '合成乙',
      'bank.number': '0009',
      'bank.dueOn': '2026-12-10',
    },
  };
  const api = {
    DetailDaily: vi
      .fn()
      .mockResolvedValue({ snapshot: '旧快照', items: [row] }),
    ListDaily: vi.fn().mockResolvedValue({ day: '2026-12-12' }),
  };
  const { reenter } = await readFormer(api, query);
  expect(reenter).toContain('bank');
  expect(api.DetailDaily).toHaveBeenCalledWith(query);
  await expect(readFormer(api, undefined)).rejects.toMatchObject({ code: 409 });
  expect(api.DetailDaily).toHaveBeenCalledTimes(1);
});

// 不因同名、账号不存在或停用就当成已核绑定。
it('缺登记、冲突及未认领账号不能关联，明确选择核实登记后沿用原号', () => {
  expect(verifiedBinding('NONE', '001', true)).toBeUndefined();
  expect(verifiedBinding('TAKEN', '001', true)).toBeUndefined();
  expect(verifiedBinding('EXISTING', '', true)).toBeUndefined();
  expect(verifiedBinding('EXISTING', '001', false)).toBeUndefined();
  expect(verifiedBinding('EXISTING', '001', true)).toBe('001');
});
