// 01-02a/e 使用真实本人空范围与浏览器中断，保护分支不冒充真实撤权。
import { expect, test } from '@playwright/test';

import { openOrg01 } from './org01-ui.tools';

test.use({
  channel: 'chrome',
  launchOptions: {
    args: [
      '--disable-background-networking',
      '--disable-sync',
      '--disable-notifications',
      '--disable-component-update',
      '--disable-default-apps',
      '--disable-extensions',
      '--no-first-run',
      '--proxy-server=127.0.0.1:1',
      '--proxy-bypass-list=127.0.0.1',
      '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
    ],
  },
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
});

test('01-02a/e 成功空集、断网无计数及键盘恢复', async ({ page }) => {
  const reading = page.waitForResponse((response) =>
    response.url().endsWith('/hcm/my-scopes'),
  );
  await openOrg01(page, 'HR01_EMPTY_MEMBER');
  const initial = await reading;
  expect(initial.status()).toBe(200);
  await expect(
    page.getByText('当前有效范围 0 条', { exact: true }),
  ).toBeVisible();
  let interrupted = true;
  await page.route('**/admin/v1/hcm/my-scopes', async (route) => {
    if (interrupted) return route.abort('failed');
    return route.continue();
  });
  // 浏览器中止传输不会产生 HTTP 响应，核对实际失败事件。
  const failed = page.waitForEvent('requestfailed', (request) =>
    request.url().endsWith('/hcm/my-scopes'),
  );
  await page.getByTestId('personal-refresh').click();
  await failed;
  await expect(
    page.getByText('暂时无法读取，请重试', { exact: true }),
  ).toBeVisible();
  await expect(page.locator('[data-personal="count"]')).toHaveCount(0);
  interrupted = false;
  await page.getByTestId('personal-refresh').focus();
  const retry = page.waitForResponse((response) =>
    response.url().endsWith('/hcm/my-scopes'),
  );
  await page.keyboard.press('Enter');
  const response = await retry;
  expect(response.status()).toBe(200);
  await expect(
    page.getByText('当前有效范围 0 条', { exact: true }),
  ).toBeVisible();
});

// 有值时中断该区，验证真实键盘重试和独立恢复。
test('01-02e 非空响应中断到恢复', async ({ page }) => {
  await openOrg01(page, 'HR01_SCOPED_MEMBER');
  const rows = page.locator('[data-personal=row]');
  await expect(rows.first()).toBeVisible();
  const count = page.locator('[data-personal=count] span');
  const initial = await count.innerText();
  const button = page.getByTestId('personal-refresh');
  await page.route(
    '**/admin/v1/hcm/my-scopes',
    (route) => route.abort('failed'),
    { times: 1 },
  );
  await button.click();
  await expect(count).toHaveCount(0);
  await expect(rows).toHaveCount(0);
  await expect(
    page.getByText('暂时无法读取，请重试', { exact: true }),
  ).toBeVisible();
  await button.focus();
  await page.keyboard.press('Enter');
  await expect(count).toHaveText(initial);
  await expect(rows.first()).toBeVisible();
  await expect(button).toBeFocused();
});
