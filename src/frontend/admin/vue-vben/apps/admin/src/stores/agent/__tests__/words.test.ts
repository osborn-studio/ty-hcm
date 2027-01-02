// 页面用到的文字都要有，没人用的不留。中英文是否对应由 notice.test.ts 核对。
import { expect, it } from 'vitest';

import zh from '#/locales/langs/zh-CN/agent.json';

// 用到这组文字的全部源码，不含测试。
const sources = import.meta.glob<string>(
  [
    '../*.ts',
    '../../../layouts/shell/use-self-menus.ts',
    '../../../router/routes/agent.ts',
    '../../../views/app/agent/*.{ts,vue}',
    '../../../views/app/opm/user/list/agent-tokens.vue',
  ],
  { eager: true, import: 'default', query: '?raw' },
);
const code = Object.values(sources).join('\n');

/** 展开成「组.名称」的形式。 */
function names(node: object, prefix = 'agent.'): string[] {
  return Object.entries(node).flatMap(([name, value]) =>
    typeof value === 'object'
      ? names(value, `${prefix}${name}.`)
      : [`${prefix}${name}`],
  );
}

// 代码里写到的词条，逐个核对。
it('写明的词条都存在', () => {
  const known = new Set(names(zh));
  const used = [...code.matchAll(/'(agent\.[\w.]+)'/g)].map(([, key]) => key);
  expect(used.length).toBeGreaterThan(50);
  expect(used.filter((key) => !known.has(key ?? ''))).toEqual([]);
});

// 按值拼出来的词条只有这四组。
it('没有多余的词条', () => {
  const built =
    /^agent\.(?:reason\.|scope\.(?!join)|status\.[A-Z]+$|device\.(?:cli|mcp|other)$)/;
  const spare = names(zh).filter(
    (key) => !built.test(key) && !code.includes(`'${key}'`),
  );
  expect(spare).toEqual([]);
});
