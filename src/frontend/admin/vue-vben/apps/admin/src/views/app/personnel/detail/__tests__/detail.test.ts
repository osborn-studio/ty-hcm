// 日名册详情只展示当前公司、当前查看日期下的获权资料。
import { expect, it, vi } from 'vitest';

import {
  detailActions,
  detailGroups,
  detailReader,
  salaryText,
} from '../model';

// 整块无权时不得保留标题或无值行。
it('无工资卡证权限时整块移除，姓名与工号保持原值', () => {
  const groups = detailGroups(
    {
      fields: { name: '示例甲', staffNo: '0007', company: 'a' },
      names: { company: '甲公司' },
    },
    '无名称',
  );
  expect(groups.basic).toEqual([
    { label: 'name', value: '示例甲' },
    { label: 'company', value: '甲公司' },
  ]);
  expect(groups.pay).toEqual([]);
  expect(groups.job).toEqual([]);
});

// 多公司时总数和用工条件按公司展示，账户字段只列一次。
it('两个公司切换时分开工号和工资，共用卡号只出现一次', () => {
  const row = {
    fields: { staffNo: '0007', 'bank.number': '00001234' },
    companies: { a: '甲', b: '乙' },
    salary: '9999999999999999.01',
  };
  const groups = detailGroups(row, '');
  expect(groups.basic).toContainEqual({
    label: 'bankNumber',
    value: '00001234',
  });
  expect(groups.pay).toEqual([]);
  expect(groups.job).toContainEqual({ label: 'staffNo', value: '0007' });
  expect(salaryText(row.salary)).toBe('9,999,999,999,999,999.01');
});

// 在职不代表能够办理，历史和离职记录没有入口。
it('历史、离职和未授权只读，试用期到期仍需人工办理', () => {
  const row = {
    actions: ['regularize', 'transfer', 'exit'],
    fields: { status: 'PROBATION' },
  };
  expect(detailActions(row, false)).toEqual([]);
  expect(detailActions({ ...row, fields: { status: '已离职' } }, true)).toEqual(
    [],
  );
  expect(detailActions({ ...row, actions: [] }, true)).toEqual([]);
  expect(detailActions(row, true)).toEqual(['exit', 'move', 'regularize']);
  expect(
    detailActions({ ...row, fields: { status: 'REGULAR' } }, true),
  ).toEqual(['exit', 'move']);
});

// 旧响应后到也不能覆盖新公司，抽屉关闭后全部清场。
it('切换公司立即清除前一家公司资料和照片，迟到响应无效', async () => {
  const clear = vi.fn();
  const reader = detailReader(clear);
  let resolve!: (row: { key: string }) => void;
  const first = reader.load(
    () =>
      new Promise((done) => {
        resolve = done;
      }),
  );
  await reader.load(async () => ({ key: 'b', photos: ['BANK'] }));
  resolve({ key: 'a' });
  await first;
  expect(reader.row.value?.key).toBe('b');
  const next = reader.load(async () => ({ key: 'c' }));
  expect(reader.row.value).toBeUndefined();
  expect(clear).toHaveBeenCalledTimes(3);
  await next;
  expect(reader.row.value?.photos).toBeUndefined();
  reader.clear();
  expect(reader.row.value).toBeUndefined();
});
