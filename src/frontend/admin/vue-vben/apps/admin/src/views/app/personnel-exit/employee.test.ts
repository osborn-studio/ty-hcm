// 花名册交接和换员工边界。
import { expect, it, vi } from 'vitest';

import {
  employeeLabel,
  initialEmployee,
  latestEmployee,
  visibleJob,
} from './employee';

// 路由不得单独定位员工。
it('按离职业务和行键取一次原查询，失效后不得重新搜索代选', async () => {
  const query = { day: '2026-12-24', key: 'once', snapshot: 'original' };
  const take = vi.fn().mockReturnValueOnce(query);
  const read = vi.fn().mockResolvedValue({
    snapshot: 'original',
    items: [{ key: 'once', actions: ['exit'] }],
  });
  expect(await initialEmployee('once', take, read)).toMatchObject({
    key: 'once',
  });
  expect(take).toHaveBeenCalledWith('exit', 'once');
  expect(read).toHaveBeenCalledWith(query);
  await expect(initialEmployee('once', take, read)).rejects.toMatchObject({
    code: 409,
  });
  expect(read).toHaveBeenCalledTimes(1);
});

// 迟到、错人和过期快照都不能继续办理。
it.each([
  { key: 'wrong', actions: ['exit'] },
  { key: 'once', actions: [] },
])('只采用重新核准的原工作', async (row) => {
  const read = vi.fn().mockResolvedValue({ snapshot: 's', items: [row] });
  await expect(
    initialEmployee('once', () => ({ snapshot: 's', key: 'once' }), read),
  ).rejects.toMatchObject({ code: 409 });
});

// 不回显内部业务键。
it('只显示获权名称、工号和岗位字段', () => {
  const employee = {
    fields: {
      name: '合成员工',
      staffNo: '0008',
      company: 'a',
      status: 'ACTIVE',
    },
    names: { company: '甲公司', status: '正式' },
  };
  expect(employeeLabel(employee)).toBe('合成员工 · 0008 · 甲公司');
  expect(visibleJob(employee)).toEqual([
    { key: 'company', value: '甲公司' },
    { key: 'status', value: '正式' },
  ]);
});

// 首次保存冲突后回读原工作，不能使用未刷新过的在职信息。
it('首次建稿遇到冲突先按原名册查询核实同一工作', async () => {
  const query = { day: '2026-12-24', key: 'once', snapshot: 's' };
  const current = { employmentNo: '08', key: 'once', actions: ['exit'] };
  const read = vi.fn().mockResolvedValue({ snapshot: 's', items: [current] });
  expect(await latestEmployee(current, query, read)).toEqual(current);
  expect(read).toHaveBeenCalledWith(query);
  await expect(
    latestEmployee({ ...current, employmentNo: '09' }, query, read),
  ).rejects.toMatchObject({ code: 409 });
});
