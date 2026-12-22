// 仅使用独立运行单中的真实站点，禁止复用人工门户和外部资源。
import type { Page } from '@playwright/test';

import { readFileSync } from 'node:fs';
import process from 'node:process';

import { expect, test } from '@playwright/test';

test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
});
test.setTimeout(180_000);

// 运行单的站点与接口须各自匹配本轮独立高端口。
function isolatedOrigin() {
  const { HR01_API: api, HR01_ORIGIN: web, HR01_RECORD: path } = process.env;
  const local = /^http:\/\/127\.0\.0\.1:[1-5]\d{4}$/u;
  if (
    !path ||
    !web ||
    !api ||
    web === api ||
    !local.test(api) ||
    !local.test(web)
  ) {
    throw new Error('隔离地址无效');
  }
  const record = JSON.parse(readFileSync(path, 'utf8'));
  if (record.api !== api || record.web !== web || !record.run) {
    throw new Error('本轮服务不匹配');
  }
  return web;
}

// 从首页以虚构账号进入独立集团账套。
async function signIn(page: Page) {
  const origin = isolatedOrigin();
  const secret = process.env.UX_SAMPLE_PASSWORD;
  if (!secret) throw new Error('未准备样本');
  await page
    .context()
    .route('**/*', (route) =>
      new URL(route.request().url()).origin === origin
        ? route.continue()
        : route.abort('blockedbyclient'),
    );
  await page.goto(origin);
  await page.locator('input').first().fill('demo_admin');
  const field = page.locator('input[type=password]');
  await field.fill(secret);
  await field.press('Enter');
}

// 断言来自同源的实际响应，不能从界面文字推断账套时间。
async function verifyRead(page: Page) {
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/admin/v1/hcm/my-scopes',
  );
  await page.getByTestId('book-1').click();
  const read = await response;
  expect(read.status()).toBe(200);
  expect(read.request().method()).toBe('GET');
  expect(new URL(read.url()).search).toBe('');
  const body = await read.json();
  expect(body.context.bookId).toBe('1');
  expect(body.context.timeZone).toBe('Asia/Shanghai');
  expect(Number.isFinite(Date.parse(body.context.evaluatedAt))).toBe(true);
  await expect(page.getByTestId('workbench-book')).toContainText('集团总账套');
  await expect(
    page.getByRole('heading', { name: /我的(数据|授权)范围/u }),
  ).toBeVisible();
}

// 双视口均须访问正常首页。
for (const viewport of [
  { height: 768, width: 1366 },
  { height: 1080, width: 1920 },
]) {
  test(`本人读取与账套同源 ${viewport.width}`, async ({ page }) => {
    page.setDefaultTimeout(60_000);
    await page.setViewportSize(viewport);
    await signIn(page);
    await verifyRead(page);
  });
}
