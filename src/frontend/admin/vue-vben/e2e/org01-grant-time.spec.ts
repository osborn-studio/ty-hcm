// 真实隔离服务的直授本人回读。仅允许登录和只读请求。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { isolate } from './org01-isolation';

test.use({
  channel: 'chrome',
  launchOptions: {
    args: [
      '--disable-notifications',
      '--disable-background-networking',
      '--disable-sync',
      '--proxy-server=127.0.0.1:1',
      '--proxy-bypass-list=127.0.0.1',
    ],
  },
  locale: 'zh-CN',
  permissions: [],
  serviceWorkers: 'block',
  trace: 'off',
});
test.setTimeout(180_000);

// 单账虚构用户无须主动选账，直接等待本人接口判定。
async function readPersonal(page: Page) {
  const web = await isolate(page.context());
  const secret = process.env.UX_SAMPLE_PASSWORD;
  if (!secret) throw new Error('缺虚构账号运行单');
  await page.goto(web);
  await page.locator('input').first().fill('demo_audit');
  const password = page.locator('input[type=password]');
  await password.fill(secret);
  const response = page.waitForResponse(
    (r) => r.url() === `${web}/admin/v1/hcm/my-scopes`,
  );
  await password.press('Enter');
  const read = await response;
  expect(read.status()).toBe(200);
  expect(read.request().method()).toBe('GET');
  return read.json();
}

// 用独立格式化路径从真实响应算期待值，不用浏览器默认时区。
function expected(until: string, zone: string) {
  const parts = new Intl.DateTimeFormat('sv-SE', {
    dateStyle: 'short',
    hourCycle: 'h23',
    timeStyle: 'medium',
    timeZone: zone,
  });
  return parts.format(new Date(until)) + (until.match(/\.\d+/u)?.[0] ?? '');
}

// 双浏览器时区比较同一账套同一来源，禁止自动 use 或写入。
for (const [timezoneId, width, height] of [
  ['Asia/Shanghai', 1366, 768],
  ['America/New_York', 1920, 1080],
] as const) {
  test.describe(timezoneId, () => {
    test.use({ timezoneId, viewport: { height, width } });
    test('同一原始直授按账套当前截止显示', async ({ page }) => {
      page.setDefaultTimeout(90_000);
      const writes: string[] = [];
      page.on('request', (request) => {
        const path = new URL(request.url()).pathname;
        if (
          request.method() === 'POST' &&
          path.startsWith('/admin/v1/') &&
          path !== '/admin/v1/login'
        )
          writes.push(path);
      });
      const { context, items } = await readPersonal(page);
      expect(context).toMatchObject({ bookId: '1', timeZone: 'Asia/Shanghai' });
      expect(items).toHaveLength(1);
      await verifyRow(page, items[0], context);
      expect(writes).toEqual([]);
    });
  });
}

// 只按获准资料核对，不保留响应原文。
async function verifyRow(
  page: Page,
  item: Record<string, string>,
  context: Record<string, string>,
) {
  if (!item.until || !context.evaluatedAt || !context.timeZone)
    throw new Error('授权截止、核验时刻或账套时区缺失');
  expect(Date.parse(item.until) > Date.parse(context.evaluatedAt)).toBe(true);
  const row = page.locator('[data-personal="row"]');
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('个人直接授权');
  await expect(row).toContainText('当前有效截止');
  await expect(row).toContainText(expected(item.until, context.timeZone));
  await expect(row).toContainText('北京时间');
  await expect(row).not.toContainText(/STORE|STATELESS|T\d{2}:\d{2}:\d{2}.*Z/u);
}
