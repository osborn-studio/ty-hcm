// 查找只给出去处，真正的查询由目标清单按本人权限去做。
import type { ShellPage } from './nav';

/** 要打开的地址。 */
export interface ShellTarget {
  /** 页面地址。 */
  path: string;
  /** 带过去的条件。 */
  query?: Record<string, string>;
}

/** 一个查找去处。 */
export interface FindItem {
  /** 固定代号，页面名称对得上时是 page。 */
  key: string;
  /** 页面名称，只在 page 时有。 */
  name?: string;
  /** 打开的地址。 */
  to: ShellTarget;
}

// 能按姓名查的清单，员工在前。
const lists = [
  { key: 'people', path: '/app/personnel' },
  { key: 'approve', path: '/app/workbench/pending' },
];

/** 按输入给出去处。没有权限的清单和空白文字都没有去处。 */
export function findTargets(text: string, pages: ShellPage[]): FindItem[] {
  const name = text.trim();
  if (!name) return [];
  const allowed = new Set(pages.map((page) => page.path));
  return [
    ...lists
      .filter((list) => allowed.has(list.path))
      .map(({ key, path }) => ({ key, to: { path, query: { name } } })),
    // 页面名称包含输入的文字。
    ...pages
      .filter((page) => page.name.includes(name))
      .map((page) => ({
        key: 'page',
        name: page.name,
        to: { path: page.path },
      })),
  ];
}
