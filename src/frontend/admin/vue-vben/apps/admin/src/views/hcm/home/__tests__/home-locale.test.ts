// 工作台的管理范围提示须在中英文语言包中同时提供。
import { expect, it } from 'vitest';

import enUS from '../../../../locales/langs/en-US/hcm.json';
import zhCN from '../../../../locales/langs/zh-CN/hcm.json';

const keys = ['book', 'restricted', 'selectionRequired', 'unassigned'] as const;

// 任一语言缺少文案都会直接显示键名。
it.each(keys)('中英文均提供 hcm.home.%s', (key) => {
  expect(zhCN.home[key]).toBeTruthy();
  expect(enUS.home[key]).toBeTruthy();
});

// 未分配提示沿用已确认的需求文案。
it('未分配提示写明尚未分配管理范围', () => {
  expect(zhCN.home.unassigned).toContain('尚未分配管理范围');
});
