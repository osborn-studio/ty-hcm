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

// 每页沿用原快照，部分门店缺少已选列则拒绝生成。
it('预览跨页核对全部人员，只展示公司和工号', async () => {
  const page = vi
    .fn()
    .mockResolvedValueOnce({
      total: 2,
      snapshot: 's',
      items: [
        {
          fields: { company: '1', staffNo: '0007', name: '示例' },
          names: { company: '甲' },
        },
      ],
    })
    .mockResolvedValueOnce({
      total: 2,
      snapshot: 's',
      items: [
        { fields: { company: '2', staffNo: '0008' }, names: { company: '乙' } },
      ],
    });
  const result = await exportPreview({ snapshot: 's', size: 1, page: 2 }, page);
  expect(page.mock.calls.map(([q]) => q.page)).toEqual([1, 2]);
  expect(page).toHaveBeenLastCalledWith({ snapshot: 's', page: 2, size: 1 });
  expect(result.rows).toEqual([
    { company: '甲', staffNo: '0007' },
    { company: '乙', staffNo: '0008' },
  ]);
  expect(result.partial).toContain('name');
});

// 失权、文件失效和未签发都不得产生旧文件下载。
it('签发、授权及有效期全部满足才能下载', () => {
  const completed = {
    state: 'COMPLETED',
    requestId: 'r',
    batchId: '0001',
    version: '02',
    digest: 'd',
    expiresAt: '2026-12-29T00:00:00Z',
  };
  const now = Date.parse('2026-12-28T00:00:00Z');
  expect(exportState(completed, true, now)).toBe('ready');
  expect(exportState(completed, false, now)).toBe('denied');
  expect(exportState(completed, true, now + 86400000)).toBe('expired');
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
