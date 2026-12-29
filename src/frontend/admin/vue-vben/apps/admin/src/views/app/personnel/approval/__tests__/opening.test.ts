// 在职名单按核对人的完整范围加载，各公司的行合并为一次决定。
import { expect, it, vi } from 'vitest';

import {
  batchCounts,
  listBatches,
  openingRows,
  submitGroups,
} from '../opening';

// 多个入口只查询一次。服务端返回全部获权门店，不按入口再过滤名单。
it('多授权对象的所有门店都能进入，跨公司整组显示名称和原工号', async () => {
  const stores = ['甲店', '乙店'];
  const items = stores.map((title, i) => ({ title, batchKey: String(i) }));
  const list = vi.fn().mockResolvedValue({ items, total: 2 });
  const page = await listBatches(list, ['对象甲', '对象乙'], {
    page: 1,
    size: 20,
  });
  expect(list).toHaveBeenCalledTimes(1);
  expect(page.items?.map((item) => item.title)).toEqual(stores);
  const rows = openingRows([
    {
      groupId: '07',
      snapshot: 's',
      sameName: true,
      rows: stores.map((storeName, i) => ({
        fields: { storeName, companyName: `合成公司${i}`, staffNo: `00${i}` },
      })),
    },
  ]);
  expect(rows).toHaveLength(1);
  expect(rows[0]?.lines).toEqual([
    { company: '合成公司0', store: '甲店', staffNo: '000' },
    { company: '合成公司1', store: '乙店', staffNo: '001' },
  ]);
});

// 核对结论必须覆盖本批的每个人，退回应说明问题。
it('按人数而非任职行统计，未核完和缺原因不得确认', () => {
  const choices = [{ action: 'PASS' }, { action: 'RETURN', note: '' }];
  expect(batchCounts(choices, 3).ready).toBe(false);
  expect(batchCounts(choices, 2).ready).toBe(false);
  choices[1] = { action: 'RETURN', note: '原号有误' };
  expect(batchCounts(choices, 2)).toMatchObject({
    passed: 1,
    returned: 1,
    ready: true,
    checked: 2,
  });
});

// 每人一笔，已明确成功的不再重交。
it('中途失败保留已完成标记及其余人的请求号', async () => {
  const rows = ['a', 'b', 'c'].map((groupId) => ({
    groupId,
    snapshot: 's',
    action: 'PASS',
    done: false,
    requestId: groupId,
  }));
  const write = vi
    .fn()
    .mockResolvedValueOnce({ state: 'APPLIED' })
    .mockRejectedValueOnce({ code: 429 })
    .mockResolvedValue({ state: 'APPLIED' });
  await expect(submitGroups(write, '门店', rows)).rejects.toMatchObject({
    code: 429,
  });
  expect(rows.map((row) => row.done)).toEqual([true, false, false]);
  await submitGroups(write, '门店', rows);
  expect(write.mock.calls.map(([v]) => v.requestId)).toEqual([
    'a',
    'b',
    'b',
    'c',
  ]);
});
