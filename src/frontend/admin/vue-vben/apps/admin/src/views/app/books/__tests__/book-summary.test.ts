// 业务摘要与路由呈现不能替代服务端核权。
import { expect, it } from 'vitest';

import {
  bookSummary,
  presentBooksRoute,
  settingsEntry,
  showSwitch,
} from '../book-summary';

const allowed = {
  name: '云松2店',
  id: '34',
  scopeState: 'READY',
  admin: true,
  business: 'HR',
  organizationNames: ['云松品牌'],
};
it('品牌管理显示获权摘要但不能进入企业共享设置', () => {
  expect(bookSummary(allowed, 'zh-CN')).toBe('人力资源 · 云松品牌');
  expect(settingsEntry(allowed, 0)).toBe(false);
  expect(settingsEntry({ ...allowed, enterpriseManagement: true }, 0)).toBe(
    true,
  );
  expect(settingsEntry(allowed, 1)).toBe(true);
  expect(bookSummary({ ...allowed, scopeState: 'RESTRICTED' }, 'zh-CN')).toBe(
    '仅限已授权的业务范围',
  );
  expect(bookSummary({ ...allowed, organizationNames: [] }, 'zh-CN')).toBe(
    '范围暂时无法核实',
  );
  expect(bookSummary(allowed, 'en-US')).toBe('Human resources · 云松品牌');
});
it('单账和待选不显示切换，已选多账显示', () => {
  expect(showSwitch(undefined, 3)).toBe(false);
  expect(showSwitch(allowed, 1)).toBe(false);
  expect(showSwitch(allowed, 2)).toBe(true);
});
it('保留已授权选账路由并隐藏日常管理菜单，不创建新路由', () => {
  const entry = {
    component: '/app/books/index',
    name: 'EnterpriseBooks',
    path: '/app/books',
    meta: { title: '账套管理' },
  };
  const root = {
    component: 'BasicLayout',
    name: 'App',
    path: '/app',
    redirect: '/app/workbench',
    children: [entry],
  };
  const menus = presentBooksRoute([root]);
  expect(menus[0]?.children?.[0]?.meta?.hideInMenu).toBe(true);
  expect(menus[0]?.children?.[0]?.path).toBe('/app/books');
  expect(presentBooksRoute([])).toEqual([]);
  expect(
    presentBooksRoute([{ ...root, redirect: entry.path }])[0]?.children?.[0]
      ?.meta?.hideInMenu,
  ).not.toBe(true);
});
