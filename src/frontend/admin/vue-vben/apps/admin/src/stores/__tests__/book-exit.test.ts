// 账套核实不了时的「退出登录」也是主动退出，之后不自动再用飞书登录。
import { beforeEach, expect, it, vi } from 'vitest';

import { restrictContradiction } from '../book-monitor';
import { autoHeld } from '../feishu/auto-login';

// 只测两个按钮，其他依赖用替身。
vi.mock('#/api/composables/books', () => ({ listBooks: vi.fn() }));
vi.mock('#/router', () => ({ router: {} }));
vi.mock('#/transport/rest', () => ({ releaseBookRequests: vi.fn() }));
vi.mock('@vben/stores', () => ({
  useAccessStore: vi.fn(),
  useTabbarStore: vi.fn(),
}));

beforeEach(() => localStorage.clear());

it('点「退出登录」后停用自动登录，点刷新不影响', () => {
  // 两个按钮都会重新加载页面，这里拦下。
  const reload = vi
    .spyOn(window.location, 'reload')
    .mockImplementation(() => {});
  restrictContradiction();
  const buttons = [...document.querySelectorAll('button')];
  const find = (text: RegExp) =>
    buttons.find((item) => text.test(item.textContent ?? ''));
  // 刷新只是重新核实，不算退出。
  find(/刷新|Reload/)?.click();
  expect(autoHeld()).toBe(false);
  find(/退出登录|Sign out/)?.click();
  expect(autoHeld()).toBe(true);
  reload.mockRestore();
});
