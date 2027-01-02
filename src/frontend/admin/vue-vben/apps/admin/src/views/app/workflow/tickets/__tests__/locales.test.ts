// 新词条中英文必须一一对应，参数也要一致。
import { expect, it } from 'vitest';

import en from '#/locales/langs/en-US/osMoves.json';
import zh from '#/locales/langs/zh-CN/osMoves.json';

// 展开成「路径 → 文字」，便于逐条比对。
function flat(source: object, path = ''): Record<string, string> {
  return Object.fromEntries(
    Object.entries(source).flatMap(([key, value]) =>
      typeof value === 'string'
        ? [[path + key, value]]
        : Object.entries(flat(value, `${path}${key}.`)),
    ),
  );
}

// 取出占位参数并排序。
const params = (text?: string) => text?.match(/\{\w+\}/g)?.toSorted() ?? [];

it('中英文键和参数一致，没有空词条', () => {
  const [left, right] = [flat(zh), flat(en)];
  expect(Object.keys(right).toSorted()).toEqual(Object.keys(left).toSorted());
  for (const [key, text] of Object.entries(left)) {
    expect(text.trim() && right[key]?.trim(), key).toBeTruthy();
    // 英文带数量时分单数和复数两种写法，每一种都要带齐参数。
    for (const form of right[key]?.split(' | ') ?? [])
      expect(params(form), key).toEqual(params(text));
  }
});
