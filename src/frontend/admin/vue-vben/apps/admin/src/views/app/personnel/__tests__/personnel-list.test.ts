// 查询条件按业务日历生成，不使用当前浏览器 UTC 日期。
import { expect, it } from 'vitest';

import {
  firstPage,
  initialFilters,
  nextPage,
  restoreFilters,
} from '../roster-query';

// 仅有显式观察期才能搜索。
it('姓名等无依据字段不传，保留工号前导零并按雇佣读取', () => {
  const form = initialFilters();
  expect(() => firstPage(form)).toThrow();
  form.date = '2026-02-29';
  expect(() => firstPage(form)).toThrow();
  form.date = '2028-02-29';
  form.staffNo = ' 0007 ';
  Object.assign(form, { name: '隐藏' });
  expect(firstPage(form)).toEqual({
    staffNo: '0007',
    day: '2028-02-29',
    view: 'ACTIVE',
    grain: 'EMPLOYMENT',
    page: 1,
    size: 20,
  });
});

// 切换月份、粒度和返回定位都从已提交条件恢复。
it('翻页沿用快照，重新检索舍弃快照，月份与日互斥', () => {
  const form = {
    ...initialFilters(),
    period: 'month' as const,
    date: '2026-12',
    view: 'HISTORY',
    grain: 'SEGMENT',
  };
  const q = firstPage(form);
  expect(q).not.toHaveProperty('day');
  expect(q).not.toHaveProperty('staffNo');
  expect(q.month).toBe('2026-12');
  const page = nextPage(q, 'old', 2);
  expect(page).toEqual({ ...q, snapshot: 'old', page: 2 });
  expect(firstPage(restoreFilters(page))).toEqual(q);
  expect(() => nextPage(q, '', 2)).toThrow();
  expect(() => firstPage({ ...form, size: 101 })).toThrow();
});
