// 角色几处界面用到的新词条：中英两份键名一致、都有内容，动作按钮一个不缺。
import { expect, it } from 'vitest';

import en from '../../../../../locales/langs/en-US/osAccess.json';
import zh from '../../../../../locales/langs/zh-CN/osAccess.json';

// 展开成「上级.下级」的键名和内容。
function flat(value: object, prefix = ''): [string, string][] {
  return Object.entries(value).flatMap(([key, item]) =>
    typeof item === 'object'
      ? flat(item, `${prefix}${key}.`)
      : ([[`${prefix}${key}`, String(item)]] as [string, string][]),
  );
}
const words = { en: new Map(flat(en)), zh: new Map(flat(zh)) };

it('整份词条中英键名一致，没有空内容', () => {
  expect([...words.en.keys()].sort()).toEqual([...words.zh.keys()].sort());
  for (const text of [...words.en.values(), ...words.zh.values()])
    expect(text).toBeTruthy();
});

it('页面里写到的词条都有', () => {
  const sources = import.meta.glob<string>('../*.vue', {
    eager: true,
    import: 'default',
    query: '?raw',
  });
  const used = Object.values(sources).flatMap((text) =>
    [...text.matchAll(/'osAccess\.([\w.]+)'/g)].map((match) => match[1] ?? ''),
  );
  expect(used.length).toBeGreaterThan(0);
  expect(used.filter((key) => !words.zh.has(key))).toEqual([]);
});

it.each([
  'CREATE',
  'EDIT',
  'ENABLE',
  'DISABLE',
  'DELETE',
  'ARCHIVE',
  'COPY',
  'TEMPLATE',
  'RESTORE',
])('确认按钮 %s 写了动作和对象', (action) => {
  expect(words.zh.get(`role.do.${action}`)).toBeTruthy();
  expect(words.en.get(`role.do.${action}`)).toBeTruthy();
});
