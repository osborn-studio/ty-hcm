import type { Page } from '@playwright/test';

// 新增页面验收只使用运行单提供的隔离身份，不写死账号或凭据。
import process from 'node:process';

import { expect } from '@playwright/test';

import { isolate } from './org01-isolation';
import { writePath } from './read-posts.tools';
import { type Entry, openEntry } from './shell.tools';

// 从首页登录指定合成身份，账套只通过现有页面选择。
export async function openOrg01(page: Page, prefix = 'HR01_MEMBER') {
  const origin = await isolate(page.context());
  const user = process.env[`${prefix}_USER`];
  const password = process.env[`${prefix}_PASSWORD`];
  if (!user || !password) throw new Error(`缺少${prefix}隔离样本`);
  await page.goto(origin);
  await page.locator('input').first().fill(user);
  const field = page.locator('input[type=password]');
  await field.fill(password);
  await field.press('Enter');
  await expect(
    page.getByTestId('workbench-book').or(page.getByTestId('book-page')),
  ).toBeVisible({ timeout: 25_000 });
  const book = process.env.HR01_BOOK_ID;
  if (book && (await page.getByTestId('book-page').isVisible())) {
    await page.getByTestId(`book-${book}`).click();
  }
  await expect(page.getByTestId('workbench-book')).toBeVisible({
    timeout: 25_000,
  });
  return origin;
}

// 从真实菜单进入指定模块，不使用旧站或固定端口。
export async function openOrg01Menu(page: Page, key: Entry) {
  await openEntry(page, key);
}

// 仅记录写入的路径和方法，只读查询不算。不保存请求体、凭据或个人正文。
export function org01Requests(page: Page) {
  const writes: string[] = [];
  page.on('request', (request) => {
    const path = writePath(request);
    if (path) writes.push(`${request.method()} ${path}`);
  });
  return writes;
}

// 在两种规定视口下运行同一页面断言。
export const org01Viewports = [
  { height: 768, width: 1366 },
  { height: 1080, width: 1920 },
];
