// 账号、分配、角色三处用到的词条都存在，页面不写死颜色，也不用横线代替说明。
import { expect, it } from 'vitest';

import hcmEn from '../../../../locales/langs/en-US/hcm.json';
import accessEn from '../../../../locales/langs/en-US/osAccess.json';
import hcmZh from '../../../../locales/langs/zh-CN/hcm.json';
import accessZh from '../../../../locales/langs/zh-CN/osAccess.json';

/** 展开成「上级.下级」的键名。 */
function keys(value: object, prefix = ''): string[] {
  return Object.entries(value).flatMap(([key, item]) =>
    typeof item === 'object'
      ? keys(item, `${prefix}${key}.`)
      : [`${prefix}${key}`],
  );
}
const sources = import.meta.glob<string>(
  [
    '../*.{vue,ts}',
    '../../accounts/*.{vue,ts}',
    '../../allocations/*.{vue,ts}',
  ],
  { eager: true, import: 'default', query: '?raw' },
);
const known = new Set([...keys(accessZh, 'osAccess.'), ...keys(hcmZh, 'hcm.')]);

it('两种语言的键名一致', () => {
  expect(keys(hcmEn).sort()).toEqual(keys(hcmZh).sort());
  expect(keys(accessEn).sort()).toEqual(keys(accessZh).sort());
});

it('写全的键都有对应词条', () => {
  const used = Object.values(sources).flatMap((source) =>
    [...source.matchAll(/'((?:hcm|osAccess)\.[\w.]+)'/g)].map(
      (match) => match[1] ?? '',
    ),
  );
  expect(used.length).toBeGreaterThan(50);
  // 权限码和词条前缀相似，按冒号已排除，这里只剩词条。
  expect(used.filter((key) => !known.has(key))).toEqual([]);
});

it('拼出来的键每个动作都有词条', () => {
  const wanted = [
    ...['DISABLE', 'REBIND', 'UNBIND'].map((a) => `accountEffect${a}`),
    ...['BIND', 'CREATE', 'DISABLE', 'ENABLE', 'REBIND', 'UNBIND'].map(
      (a) => `accountConfirm${a}`,
    ),
    ...['ASSIGN', 'LIMIT', 'REVOKE'].flatMap((a) => [
      `scopeConfirm${a}`,
      `scopeEffect${a}`,
    ]),
  ];
  expect(wanted.filter((key) => !known.has(`osAccess.hcm.${key}`))).toEqual([]);
});

it('不写死颜色，不用横线当占位', () => {
  const rules =
    /text-(?:red|amber|green)-|:color=|color="(?:green|red|blue)"|'—'|:danger|\sdanger/;
  const bad = Object.entries(sources)
    .filter(([, source]) => rules.test(source))
    .map(([file]) => file);
  expect(bad).toEqual([]);
});
