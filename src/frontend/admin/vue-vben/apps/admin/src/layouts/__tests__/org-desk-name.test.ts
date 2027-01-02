// 组织待办的页面名称按词条显示，中英文都有。
import { expect, it, vi } from 'vitest';

import en from '#/locales/langs/en-US/osShell.json';
import zh from '#/locales/langs/zh-CN/osShell.json';

import { pageName } from '../shell/use-shell';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

it('组织待办用自己的名称，不和人事的我的待办混在一起', () => {
  const page = { name: '组织待办', path: '/app/opm/org_desk' };
  expect(pageName(page)).toBe('osShell.pages.orgDesk');
  expect(zh.pages.orgDesk).toBe('组织待办');
  expect(zh.pages.orgDesk).not.toBe(zh.pages.pending);
  expect(en.pages.orgDesk).toBeTruthy();
  expect(en.pages.orgDesk).not.toBe(en.pages.pending);
});
