// 导出不依赖页面隐藏列，按本次服务端授权和白名单取交集。
import { expect, it, vi } from 'vitest';

import {
  exportFields,
  exportPreview,
  exportState,
  exportTicket,
} from '../roster-export';

// 不从详情字段推导导出权，手机号单独授权。
it('不提供证件、卡号、工资金额、照片和无权列', () => {
  expect(
    exportFields([
      'name',
      'identity.number',
      'bank.number',
      'salary',
      'photos',
      'phone',
      'exitReason',
    ]),
  ).toEqual(['name', 'phone']);
  expect(exportFields()).toEqual([]);
});

// 两个门店的合成授权投影。
const firstPage = {
  total: 2,
  snapshot: 's',
  items: [
    {
      fields: { company: '1', staffNo: '0007', name: '示例' },
      names: { company: '甲' },
    },
  ],
};

// 同一页两人有姓名，名单其余门店未全量授权。
const mixedPage = {
  ...firstPage,
  total: 200,
  items: [
    ...firstPage.items,
    {
      fields: { company: '2', staffNo: '0008', name: '示例乙' },
      names: { company: '乙' },
    },
  ],
  partialExportFields: ['name', 'phone'],
};

// 第一页的值不代表其他门店也有权，部分授权由后端单独提供。
it('预览只请求同一快照的首页，部分授权以全范围核对结果为准', async () => {
  const page = vi.fn().mockResolvedValue(mixedPage);
  const result = await exportPreview({ snapshot: 's', size: 2, page: 2 }, page);
  expect(page).toHaveBeenCalledOnce();
  expect(page).toHaveBeenCalledWith({ snapshot: 's', page: 1, size: 2 });
  expect(result.rows).toEqual([
    { company: '甲', staffNo: '0007' },
    { company: '乙', staffNo: '0008' },
  ]);
  expect(result.partial).toEqual(['name', 'phone']);
});

// 合成的签发回执。
const completed = {
  state: 'COMPLETED',
  requestId: 'r',
  batchId: '0001',
  version: '02',
  digest: 'd',
  expiresAt: '2026-12-29T00:00:00Z',
};

// 失权、文件失效和未签发都不得产生旧文件下载。
it('签发、授权及有效期全部满足才能下载', () => {
  const now = Date.parse('2026-12-28T00:00:00Z');
  expect(exportState(completed, true, now)).toBe('ready');
  expect(exportState(completed, false, now)).toBe('denied');
  expect(exportState(completed, true, now + 86_400_000)).toBe('expired');
  expect(exportState({ ...completed, state: 'EXPIRED' }, true, now)).toBe(
    'expired',
  );
  expect(exportState({ ...completed, state: 'FAILED' }, true, now)).toBe(
    'failed',
  );
  expect(exportState({ ...completed, digest: undefined }, true, now)).not.toBe(
    'ready',
  );
});

// 下载前再查，进度凭据变化不复用旧文件。
it('范围收窄或文件被替换时阻止领取', () => {
  const previous = { requestId: 'r', batchId: '1', version: '02', digest: 'd' };
  expect(exportTicket(previous, previous)).toEqual(previous);
  expect(() =>
    exportTicket(previous, { ...previous, digest: 'other' }),
  ).toThrow();
  expect(() => exportTicket(previous, {})).toThrow();
});

// 合成的签发回执。
const row = {
  state: 'COMPLETED',
  batchId: '001',
  requestId: 'r',
  version: '03',
  digest: 'd',
  expiresAt: '2099-01-01T00:00:00Z',
};

// 模拟进度变化与文件领取。
function fileApi() {
  const progress = vi
    .fn()
    .mockResolvedValueOnce({ ...row, state: 'EXPIRED' })
    .mockResolvedValueOnce({ ...row, digest: 'changed' })
    .mockResolvedValue(row);
  const download = vi.fn().mockResolvedValue({ content: 'YQ==' });
  return { progress, download };
}

// 下载请求使用新查验的四个凭据；范围收窄、失权和过期不能启动下载。
it('每次领取前回查，失权或过期不下发文件', async () => {
  const { readExport } = await import('../roster-export');
  const { progress, download } = fileApi();
  await expect(
    readExport(row, false, { progress, download }),
  ).rejects.toThrow();
  await expect(readExport(row, true, { progress, download })).rejects.toThrow();
  await expect(readExport(row, true, { progress, download })).rejects.toThrow();
  expect(download).not.toHaveBeenCalled();
  await expect(readExport(row, true, { progress, download })).resolves.toEqual({
    content: 'YQ==',
  });
  expect(progress).toHaveBeenCalledWith({ requestId: 'r' });
  expect(download).toHaveBeenCalledWith({
    requestId: 'r',
    batchId: '001',
    version: '03',
    digest: 'd',
  });
});

// 导出请求不能混入姓名以外的额外人员信息，快照与选列必需完整。
it('选列为空、部分授权或缺少快照均不能生成', async () => {
  const { exportInput } = await import('../roster-export');
  const request = { snapshot: 's', tab: 'ACTIVE', size: 20, page: 2 };
  expect(() => exportInput(request, [], ['name'], [])).toThrow();
  expect(() => exportInput(request, ['phone'], ['name'], [])).toThrow();
  expect(() => exportInput(request, ['name'], ['name'], ['name'])).toThrow();
  expect(() => exportInput({}, ['name'], ['name'], [])).toThrow();
  expect(exportInput(request, ['name'], ['name'], [])).toEqual({
    ...request,
    fields: ['name'],
  });
});

// 时间显示必须以账套时区为准，不能隐式使用浏览器本地时间。
it('导出记录按公司时区显示，跨日时使用正确日期', async () => {
  const { exportTime } = await import('../roster-export');
  expect(exportTime('2026-12-28T16:01:23.325Z', 'Asia/Shanghai')).toBe(
    '2026-12-29 00:01',
  );
  expect(exportTime('2026-12-28T16:01:23Z', 'America/Los_Angeles')).toBe(
    '2026-12-28 08:01',
  );
  expect(exportTime(undefined, 'Asia/Shanghai')).toBe('—');
  expect(exportTime('invalid', 'Asia/Shanghai')).toBe('—');
});

// 万人名单最多向后台读取一次，不在浏览器遍历其他页。
it('大名单从原快照第一页取五个示例，预览不包含姓名', async () => {
  const query = { page: 4, size: 20, snapshot: 's' };
  const items = Array.from({ length: 20 }, (_, i) => ({
    fields: { staffNo: `00${i}`, name: '示例' },
  }));
  const page = vi
    .fn()
    .mockResolvedValue({ snapshot: 's', total: 10_000, items });
  const result = await exportPreview(query, page);
  expect(page).toHaveBeenCalledTimes(1);
  expect(page).toHaveBeenCalledWith({ ...query, page: 1 });
  expect(result.rows).toEqual(
    Array.from({ length: 5 }, (_, i) => ({
      staffNo: `00${i}`,
      company: undefined,
    })),
  );
});

// 仅一页也须检查返回的快照，不能把旧预览与新条件混用。
it('导出预览名单变化提示重新查询', async () => {
  const read = vi.fn().mockResolvedValue({ ...firstPage, snapshot: 'other' });
  await expect(
    exportPreview({ page: 1, size: 20, snapshot: 's' }, read),
  ).rejects.toMatchObject({ code: 409 });
  expect(read).toHaveBeenCalledOnce();
});

// 文件已过期和撤权不同，过期状态必须回填到原行且不领文件。
it('领取复核过期，更新同一份文件并保留重新导出入口', async () => {
  const { readExport } = await import('../roster-export');
  const { progress, download } = fileApi();
  const update = vi.fn();
  await expect(
    readExport(row, true, { progress, download, update }),
  ).rejects.toMatchObject({ reason: 'PER_EXPORT_EXPIRED' });
  expect(update).toHaveBeenCalledWith(
    expect.objectContaining({
      requestId: row.requestId,
      state: 'EXPIRED',
    }),
  );
  expect(download).not.toHaveBeenCalled();
});

// 到期本地记录可能仍带旧凭据，禁止把过期文件的签发信息继续留在抽屉。
it('本地已到期也清除版本和摘要，不再读取文件', async () => {
  const { readExport } = await import('../roster-export');
  const update = vi.fn();
  const { progress, download } = fileApi();
  const stale = { ...row, expiresAt: '2001-01-01T00:00:00Z' };
  await expect(
    readExport(stale, true, { progress, download, update }),
  ).rejects.toMatchObject({ reason: 'PER_EXPORT_EXPIRED' });
  expect(update.mock.calls[0]?.[0]?.digest).toBeUndefined();
  expect(update.mock.calls[0]?.[0]?.version).toBeUndefined();
  expect(progress).not.toHaveBeenCalled();
  expect(download).not.toHaveBeenCalled();
});

// 历史抽屉已关闭时，不能把到期进度写回新窗口。
it('过期回查迟于抽屉关闭时不复原文件记录', async () => {
  const { readExport } = await import('../roster-export');
  const { progress, download } = fileApi();
  const update = vi.fn();
  await expect(
    readExport(row, true, { progress, download, update, current: () => false }),
  ).rejects.toMatchObject({ name: 'AbortError' });
  expect(update).not.toHaveBeenCalled();
  expect(download).not.toHaveBeenCalled();
});
