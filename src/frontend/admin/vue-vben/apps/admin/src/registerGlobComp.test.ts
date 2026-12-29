// 扫描正式模板，并以 Vue 真正安装的组件为准，包含随父组件注册的子组件。
import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { createApp } from 'vue';

import { expect, it } from 'vitest';
import { babelParse, parse } from 'vue/compiler-sfc';

import { registerGlobComp } from './registerGlobComp';

const root = dirname(fileURLToPath(import.meta.url)); // 应用源码目录
const app = createApp({}); // 与正式应用使用相同的安装过程
registerGlobComp(app);

// Vue 将短横线标签解析为大驼峰组件名。
function componentName(tag: string) {
  return tag
    .split('-')
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join('');
}

// 只接受真实导入的本地名称，类型导入和注释都不算。
function importedNames(source: string) {
  const names = new Set<string>();
  const ast = babelParse(source, {
    sourceType: 'module',
    plugins: ['typescript', 'jsx'],
  });
  // 命名导入取别名，默认导入取局部名称。
  for (const node of ast.program.body) {
    if (node.type !== 'ImportDeclaration' || node.importKind === 'type')
      continue;
    for (const entry of node.specifiers) {
      if (entry.type === 'ImportSpecifier' && entry.importKind === 'type')
        continue;
      names.add(entry.local.name);
    }
  }
  return names;
}

// 仅走模板元素和插槽，跳过文本插值、示例字符串和注释。
function collect(node: unknown, tags: Set<string>) {
  if (!node || typeof node !== 'object') return;
  if (
    'tag' in node &&
    typeof node.tag === 'string' &&
    node.tag.startsWith('a-')
  )
    tags.add(node.tag);
  // 只有容器和元素带有子节点。
  if ('children' in node && Array.isArray(node.children))
    for (const child of node.children) collect(child, tags);
}

// 仅在全局找不到时检查本文件导入，避免把其他页面的局部组件当成全局。
function missing(source: string) {
  const { descriptor } = parse(source);
  const tags = new Set<string>();
  if (descriptor.template?.ast) collect(descriptor.template.ast, tags);
  const unknown = [...tags].filter((tag) => !app.component(componentName(tag)));
  if (unknown.length === 0) return [];
  const imports = [descriptor.script, descriptor.scriptSetup].map((block) =>
    importedNames(block?.content ?? ''),
  );
  return unknown.filter(
    (tag) => !imports.some((names) => names.has(componentName(tag))),
  );
}

// 特别检查页面暂未用到的组合控件，防止漏掉配套插件。
it('表单、选择组和日期控件的子组件已随父组件注册', () => {
  const tags = [
    'a-radio-button',
    'a-radio-group',
    'a-checkbox-group',
    'a-range-picker',
    'a-form-item',
  ];
  expect(tags.filter((tag) => !app.component(componentName(tag)))).toEqual([]);
});

// 反例保证扫描会报错且不会把同文件别名误判为漏注册。
it('忽略本地导入、模板注释和脚本文字，报告嵌套的未注册标签', () => {
  const sample = `<script setup lang="ts">
    import { Alert as ALocal } from 'ant-design-vue';
    import type { AUnknown } from './types';
    const note = '<a-unused />';
  </script><template><div><!-- <a-sample /> --><a-local /><a-unknown /></div></template>`;
  expect(missing(sample)).toEqual(['a-unknown']);
});

// 一次列出全部文件和缺失标签，便于定位。
it('应用所有 Vue 模板使用的 a- 标签均已全局注册或本地导入', () => {
  const files = readdirSync(root, { recursive: true, encoding: 'utf8' });
  const failures = files
    .filter((file) => file.endsWith('.vue'))
    .flatMap((file) => {
      const source = readFileSync(join(root, file), 'utf8');
      return missing(source).map((tag) => [file, tag]);
    });
  expect(failures).toEqual([]);
});
