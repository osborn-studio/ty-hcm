// 公共组件的文字中英两套必须一一对应。
import { expect, it } from 'vitest';

import en from '../../../locales/langs/en-US/os.json';
import zh from '../../../locales/langs/zh-CN/os.json';

// 展开成「上级.下级」的键名。
function keys(value: object, prefix = ''): string[] {
  return Object.entries(value).flatMap(([key, item]) =>
    typeof item === 'object'
      ? keys(item, `${prefix}${key}.`)
      : [`${prefix}${key}`],
  );
}

it('中文和英文词条一致，没有空词条', () => {
  expect(keys(en).sort()).toEqual(keys(zh).sort());
  expect(JSON.stringify([zh, en])).not.toContain('""');
});

it('组件里用到的词条都存在', () => {
  const sources = import.meta.glob<string>('../*.{vue,ts}', {
    eager: true,
    import: 'default',
    query: '?raw',
  });
  const used = Object.values(sources).flatMap((source) =>
    [...source.matchAll(/'os\.([\w.]+)'/g)].map((match) => match[1] ?? ''),
  );
  expect(used.length).toBeGreaterThan(0);
  const known = keys(zh);
  expect(used.filter((key) => !known.includes(key))).toEqual([]);
});
