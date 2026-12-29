// 图 24、25、43。办理与核对时按业务名称显示计薪单位。
import { expect, it, vi } from 'vitest';

import { amount } from '../registry';

// 复用员工详情的中英文计薪文案。
vi.mock('@vben/locales', async () => {
  const labels = await import('#/locales/langs/zh-CN/personnelDetail.json');
  return {
    $t: (key: string) =>
      Reflect.get(labels.default, key.split('.').at(-1) ?? ''),
  };
});

// 实际接口给出 ISO 币种和计薪周期，十进制金额须逐字保留。
it('工资金额使用已授权的币种和周期', () => {
  expect(amount('6300.00', 'CNY', 'MONTH')).toBe('6300.00 元/月');
  expect(amount('9007199254740993.10', 'CNY', 'HOUR')).toBe(
    '9007199254740993.10 元/小时',
  );
  expect(amount('0.70', 'USD', 'DAY')).toBe('0.70 USD/天');
  expect(amount('0.10', undefined, 'UNKNOWN')).toBe('0.10');
  expect(amount(undefined, 'CNY', 'MONTH')).toBeUndefined();
});
