// 逐个扫描人事页面与其业务函数，按实际语言文件名查找词条。
import { posix } from 'node:path';

import { expect, it } from 'vitest';

// 涵盖共用组件和单据页，排除测试文件及测试数据。
const pages = import.meta.glob<string>(
  [
    '../permission/role/steward-panel.vue',
    '../{personnel*,my-entry,my-profile,workbench/pending,workbench/handled,workbench/mine,roles/personnel-fields}/**/*.{ts,vue}',
    '!../**/*.test.ts',
    '!../**/__tests__/**',
  ],
  { eager: true, import: 'default', query: '?raw' },
);
const books = import.meta.glob('../../../locales/langs/{zh-CN,en-US}/*.json', {
  eager: true,
  import: 'default',
});

// 匹配本页 const t 和从业务模块导出的翻译函数。
function localLabels(source: string) {
  const result = new Map<string, string>();
  const prefix =
    /(?:function|const)\s+(t|text|label|entryLabel|blockedText)\b[^;]{0,170}?\$t\(\u0060([\w-]+)\./g;
  for (const [, name, book] of source.matchAll(prefix)) {
    if (name && book) result.set(name, book);
  }
  return result;
}

// 目录别名和相对路径统一成 glob 的文件键。
function moduleName(file: string, path: string) {
  if (path.startsWith('#/views/app/'))
    return `${path.replace('#/views/app/', '../')}.ts`;
  return posix.join(posix.dirname(file), `${path}.ts`);
}

// 解析 import 中的别名，区分不同页面同名的 t、label 和 text。
function helpers(file: string, source: string) {
  const result = localLabels(source);
  result.set('entryLabel', 'myEntry');
  // 异动对照函数从 checks.vue 接收本页的 t 回调。
  if (file === '../personnel-move/review.ts') result.set('t', 'personnelMove');
  for (const [, names, path] of source.matchAll(
    /import\s*\{([^}]+)\}\s*from\s*'([^']+)'/g,
  )) {
    if (!names || !path) continue;
    const imported = localLabels(pages[moduleName(file, path)] ?? '');
    for (const part of names.split(',')) {
      const [name, alias] = part.trim().split(/\s+as\s+/);
      const prefix = name && imported.get(name);
      if (name && prefix) result.set(alias ?? name, prefix);
    }
  }
  return result;
}

// 只抽取文案参数，跳过条件中的枚举和插值对象内的业务值。
function references(file: string, source: string) {
  const labels = helpers(file, source);
  const keys = new Set<string>();
  const call =
    /(?<![\w$.])(\$t|t|label|text|b|blockedText|entryLabel)\(\s*(?:[\w!][^()?,;\n]*\?\s*)?['"\u0060]([\w.-]+)['"\u0060](?:\s*:\s*['"\u0060]([\w.-]+)['"\u0060])?/g;
  for (const [, fn, first, other] of source.matchAll(call)) {
    if (!fn || !first) continue;
    const prefix = labels.get(fn);
    for (const key of [first, other]) {
      if (!key) continue;
      if (fn === '$t') keys.add(key);
      else if (prefix)
        keys.add(
          `${prefix}.${fn === 'entryLabel' ? key.replaceAll('.', '_') : key}`,
        );
      else if (fn === 't') throw new Error(`${file} 缺少文案前缀 ${first}`);
    }
  }
  return keys;
}

// 逐层查找，拒绝文件名不一致、重复根对象、空值或仅一端存在的词条。
function exists(locale: string, key: string) {
  const [file, ...parts] = key.split('.');
  let value: unknown = books[`../../../locales/langs/${locale}/${file}.json`];
  for (const part of parts) {
    if (!value || typeof value !== 'object' || !Object.hasOwn(value, part))
      return false;
    value = Reflect.get(value, part);
  }
  return typeof value === 'string' && value.trim().length > 0;
}

// 两种语言分别断言，输出仅含文件路径和缺少的语言键。
it.each(['zh-CN', 'en-US'])('%s 人事页面引用的文案键均有翻译', (locale) => {
  const missing: string[] = [];
  const found = new Set<string>();
  for (const [file, source] of Object.entries(pages)) {
    for (const key of references(file, source)) {
      found.add(key);
      if (!exists(locale, key)) missing.push(`${file} ${key}`);
    }
  }
  expect(found).toContain('personnelFields.scopeTitle');
  expect(found).toContain('personnelRoster.title');
  expect(found).toContain('personnel-verify.saveFirst');
  expect(found).toContain('myProfile.unlinked');
  expect(missing).toEqual([]);
});

// 由状态、列名和材料类别拼出的词条也必须在两种语言中成对存在。
function leaves(prefix: string, node: unknown): string[] {
  if (!node || typeof node !== 'object') return [prefix];
  return Object.entries(node).flatMap(([key, value]) =>
    leaves(`${prefix}.${key}`, value),
  );
}

it('动态词条的中英文目录一致', () => {
  const missing = new Set<string>();
  for (const [path, messages] of Object.entries(books)) {
    const name = posix.basename(path, '.json');
    if (
      !name.startsWith('personnel') &&
      !['myEntry', 'myProfile'].includes(name)
    )
      continue;
    for (const key of leaves(name, messages)) {
      if (!exists('zh-CN', key) || !exists('en-US', key)) missing.add(key);
    }
  }
  expect([...missing]).toEqual([]);
});

// 只查展示值，跳过 JSON 键、枚举定义、控件标识和源码注释。
const jargon =
  /PER_[A-Z0-9_]+|\/admin\/v\d+\/|(?:^|\W)(?:[A-Z]+_)+[A-Z]+\b|\b(?:HTTP|RPC|API|JSON|SQL|UUID|URL|DTO|ID|(?:40[01349]|413|429|50[03])(?!\s*字))\b|服务端|客户端|前端|后端|请求号|请求标识|请求参数|快照|鉴权|权限码|令牌|接口|字段|枚举|幂等|回滚|回调|路由|版本号|错误码|布尔值|数据库/;

// 递归检查嵌套词条，输出名称，不输出数据。
function scanBook(key: string, value: unknown): string[] {
  if (typeof value === 'string') return jargon.test(value) ? [key] : [];
  if (!value || typeof value !== 'object') return [];
  return Object.entries(value).flatMap(([part, item]) =>
    scanBook(`${key}.${part}`, item),
  );
}

// 页面正文、静态标题和含中文的脚本文案均进入扫描。
function visibleCopy(source: string) {
  const content = source.replaceAll(/<!--[\s\S]*?-->/g, '');
  const template = content.split('<template>').slice(1).join('\n');
  const nodes = [
    ...template.matchAll(
      />([^<>{}\n]+)<|(?<![:\w-])(?:title|label|placeholder|aria-label|alt)="([^"]+)"/g,
    ),
  ];
  const literals = [
    ...content.matchAll(/['"\u0060]([^'"\u0060\n]+)['"\u0060]/g),
  ].filter(([, value]) => value && /[\u4E00-\u9FFF]/u.test(value));
  return [...nodes, ...literals].some((row) =>
    jargon.test(row[1] ?? row[2] ?? ''),
  );
}

// 区别展示文案和技术标识，防止把合法限制数字及翻译键误判为界面提示。
it('代码仅出现在属性标识和翻译键时不误报', () => {
  expect(
    visibleCopy(
      '<template><div data-id="PER_DENIED">最多 500 字</div></template>',
    ),
  ).toBe(false);
  expect(visibleCopy('<template><div>PER_DENIED</div></template>')).toBe(true);
  expect(
    visibleCopy('<template><span title="服务端出错"></span></template>'),
  ).toBe(true);
});

it('人事中文词条与页面展示文案不含接口代码和技术词', () => {
  const messages = Object.entries(books).filter(([path]) =>
    /\/zh-CN\/(?:personnel[^/]*|myEntry)\.json$/.test(path),
  );
  expect(messages.length).toBeGreaterThan(0);
  const errors = messages.flatMap(([path, book]) => scanBook(path, book));
  for (const [file, source] of Object.entries(pages))
    if (visibleCopy(source)) errors.push(file);
  expect(errors).toEqual([]);
});
