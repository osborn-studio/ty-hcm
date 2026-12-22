// 同一业务日可见的品牌节点才可解释下级的品牌外码。
import { expect, it } from 'vitest';

import { historyPage } from '../history';

it('品牌只取同日可见节点，缺失、重名冲突不猜测，正式数字名称保留', () => {
  const items = [
    { brand: 'pine', kind: 'BRAND', node: { id: 1, name: '云松品牌' } },
    {
      brand: 'pine',
      kind: 'STORE',
      node: { id: 2, name: '滨江2店', parentId: 1 },
    },
    { brand: 'lost', kind: 'STORE', node: { id: 3, name: '西湖店' } },
  ];
  const result = historyPage({ items } as never, '滨江');
  expect(result.rows[0]?.brandName).toBe('云松品牌');
  expect(result.rows[0]?.name).toBe('滨江2店');
  expect(result.org[2]?.brandName).toBeUndefined();
  const other = {
    brand: 'pine',
    kind: 'BRAND',
    node: { id: 4, name: '另一品牌' },
  };
  expect(
    historyPage({ items: [...items, other] } as never, '').org[1]?.brandName,
  ).toBeUndefined();
});
