// 查找只在本系统、本人能进的页面里找，不联网查别的系统。
import { expect, it } from 'vitest';

import { findTargets } from '../shell/find';

const pages = [
  { name: '员工花名册', path: '/app/personnel' },
  { name: '我的待办', path: '/app/workbench/pending' },
  { name: '员工离职', path: '/app/personnel/exit' },
];

it('把文字带到员工清单和待办清单', () => {
  expect(findTargets('张', pages).map((item) => item.to)).toEqual([
    { path: '/app/personnel', query: { name: '张' } },
    { path: '/app/workbench/pending', query: { name: '张' } },
  ]);
});

it('页面名称对得上时也列出页面', () => {
  const found = findTargets('离职', pages);
  expect(found.at(-1)).toMatchObject({
    key: 'page',
    name: '员工离职',
    to: { path: '/app/personnel/exit' },
  });
});

it('没有权限的去处不出现', () => {
  expect(findTargets('张', pages.slice(2))).toEqual([]);
});

it('空白文字没有去处，前后空格去掉', () => {
  expect(findTargets('  ', pages)).toEqual([]);
  expect(findTargets(' 张 ', pages)[0]?.to.query).toEqual({ name: '张' });
});
