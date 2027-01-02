// 清单、详情和几个侧栏只用统一变量，空值写成文字。逐个读源码核对，防止以后又写回去。
import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { expect, it } from 'vitest';

const home = join(dirname(fileURLToPath(import.meta.url)), '..');
const own = ['.', 'detail', 'merge', 'opening', 'profile']; // 本步负责的目录

// 只看页面和样式，审批与公共目录由别的步骤负责。
const files = own.flatMap((folder) =>
  readdirSync(join(home, folder))
    .filter((name) => /\.(?:css|vue)$/.test(name))
    .map((name) => join(folder, name)),
);
const source = (file: string) => readFileSync(join(home, file), 'utf8');

// 写死的颜色、按色相取名的类、组件库的彩色标签。
const colors = [
  /#[\da-f]{3,8}(?=[;\s"'])/i,
  /\b(?:bg|border|text)-(?:amber|blue|gray|green|red|slate|yellow)-\d+/,
  /color="(?:blue|cyan|gold|green|orange|red)"/,
  /\bcolor: (?:black|white)\b/,
];

it.each(files)('%s 不写死颜色', (file) => {
  const text = source(file);
  for (const color of colors) expect(text).not.toMatch(color);
});

it.each(files)('%s 没有值时写文字，不用横线', (file) => {
  expect(source(file)).not.toMatch(/'—'(?!\s*\?)/);
});
