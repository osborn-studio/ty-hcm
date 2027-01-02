// 页面切换要求每页只有一个根节点。根节点外多一条注释，开发时离开这页后下一页会空白。
import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

import { expect, it } from 'vitest';
import { parse } from 'vue/compiler-sfc';

const home = join(dirname(fileURLToPath(import.meta.url)), '../../views/app');

// 目录下的入口文件就是一个页面。入职页里面再嵌的几块不单独切换，不在这里。
const pages = readdirSync(home, { recursive: true, withFileTypes: true })
  .filter((file) => file.isFile() && file.name === 'index.vue')
  .map((file) => relative(home, join(file.parentPath, file.name)))
  .filter((page) => !/^personnel-entry\/.+\//.test(page));

it.each(pages)('%s 只有一个根节点', (page) => {
  const { descriptor } = parse(readFileSync(join(home, page), 'utf8'));
  const roots = descriptor.template?.ast?.children ?? [];
  // 空白和条件分支不算多出来的根节点，条件分支同一时间只画一个。
  const extra = roots.filter(
    (node) =>
      !(node.type === 2 && !node.content.trim()) &&
      !(
        node.type === 1 &&
        node.props.some(
          (prop) => prop.type === 7 && prop.name.startsWith('else'),
        )
      ),
  );
  expect(extra).toHaveLength(1);
});
