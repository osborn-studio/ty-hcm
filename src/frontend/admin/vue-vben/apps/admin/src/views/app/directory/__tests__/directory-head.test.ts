// 页面标题写现在是什么情况，没读到和没权限时不写成 0。
import { expect, it } from 'vitest';

import { headline } from '../directory-head';

// 词条键原样返回，数字接在后面。
const w = (key: string, values?: { n: string }) =>
  values ? `${key}:${values.n}` : key;
const state = {
  failure: '',
  filtered: false,
  kind: 'position' as const,
  loading: false,
  page: '岗位管理',
  size: 45,
  total: '45',
};

it('读完写数量，筛选后写找到几个', () => {
  expect(headline(state, w)).toBe('head.position:45');
  expect(headline({ ...state, filtered: true, size: 2, total: '2' }, w)).toBe(
    'found.position:2',
  );
});

it('没有资料、没有匹配各有说法', () => {
  const empty = { ...state, size: 0, total: '0' };
  expect(headline(empty, w)).toBe('empty.position');
  expect(headline({ ...empty, filtered: true }, w)).toBe('miss.position');
});

it('读取中和读取失败只写页面名，不写 0', () => {
  const empty = { ...state, size: 0, total: '0' };
  expect(headline({ ...empty, loading: true }, w)).toBe('岗位管理');
  expect(headline({ ...empty, failure: 'denied' }, w)).toBe('岗位管理');
  // 刷新时已有结果，标题不跳动。
  expect(headline({ ...state, loading: true }, w)).toBe('head.position:45');
});
