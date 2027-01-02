// 418422 仅访问本机人工演示身份，不在业务库写入任何数据。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

export const origin = 'http://127.0.0.1:5689/#';

// 每个场景均从真实登录页创建独立会话，禁止在调试日志记录口令。
export async function loginUX(page: Page, account = 'admin') {
  const password = process.env.UX_SAMPLE_PASSWORD;
  if (!password) throw new Error('缺少演示凭据');
  await page.goto(`${origin}/auth/login`);
  await page.locator('input').first().fill(`demo_${account}`);
  const field = page.locator('input[type=password]');
  await field.fill(password);
  await field.press('Enter');
  await page.waitForURL(/#\/app\//u);
}

// 没有账套的账号登录后先到「我的资料」。直接打开业务页面仍回选账页，也没有管理入口。
export async function withoutBook(page: Page) {
  await expect(page).toHaveURL(/#\/app\/my-profile$/u);
  await expect(page.locator('body')).toContainText(
    '这个账号还没有对应的员工档案',
  );
  await page.goto(`${origin}/app/workbench`);
  await expect(page.getByTestId('book-limited')).toBeVisible();
  await expect(page.getByTestId('book-switcher')).toHaveCount(0);
  await expect(page.getByTestId('book-open')).toHaveCount(0);
}

// 多账套账号必须明确选择集团账。
export async function enterGroup(page: Page) {
  await loginUX(page);
  await page.getByTestId('book-1').click();
  await expect(page.getByTestId('workbench-book')).toContainText('集团总账套');
}

// 特定端口与本机浏览器，避免生成包含凭据的跟踪文件。
export function setupUX() {
  test.use({
    channel: 'chrome',
    locale: 'zh-CN',
    trace: 'off',
    viewport: { height: 940, width: 1470 },
  });
  test.setTimeout(95_000);
}
