// 同名组织只按稳定编号定位，可见祖先仅用于导航。
import { expect, it } from 'vitest';

import { panelTree, selectVisible } from '../panel-tree';

const org = [
  { id: 1, name: '集团' },
  { id: 2, name: '滨江店', parentId: 1 },
  { id: 3, name: '西湖店', parentId: 1 },
  { id: 4, name: '前厅部', parentId: 2 },
  { id: 5, name: '前厅部', parentId: 3 },
];
it('搜索仅保留命中和可见祖先，清除条件时保留合法选择', () => {
  const result = panelTree(org, org.slice(4));
  expect(result[0]?.children?.map((x) => x.key)).toEqual([3]);
  expect(selectVisible(5, org)).toBe(5);
  expect(selectVisible(5, org.slice(3, 4))).toBe(4);
  expect(selectVisible(4, [])).toBeUndefined();
});
it('树不把隐藏祖先作为可见节点，分支根不能反推原路径', () => {
  const result = panelTree(
    [{ id: 4, name: '前厅部', parentId: 0 }],
    [{ id: 4 }],
  );
  expect(result.map((x) => x.key)).toEqual([4]);
  expect(result[0]?.title).toBe('前厅部');
});
