// 仅由隔离数据库的前置分配测试调用。用另一个浏览器会话复核撤权前后的可见范围。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { rowAction } from './directory-row.tools';
import { enterGroup, loginUX, origin, setupUX } from './organization-ux.tools';

setupUX();
async function isolated(page: Page) {
  const api = process.env.UX_WRITE_API;
  if (
    !api ||
    !/^http:\/\/127\.0\.0\.1:\d+$/u.test(api) ||
    Number(new URL(api).port) < 10_000
  )
    throw new Error('只允许隔离临时服务');
  let auth = '';
  await page.context().route('**/admin/v1/**', async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const current = await req.headerValue('authorization');
    if (current) auth = current;
    const response = await route.fetch({
      maxRedirects: 0,
      url: api + url.pathname + url.search,
    });
    await route.fulfill({ response });
  });
  return async () =>
    page.request.get(`${api}/admin/v1/hcm/my-scopes`, {
      headers: { Authorization: auth },
      maxRedirects: 0,
    });
}

test('撤权后原会话失去门店范围，重登回到无账套，历史仍然可查', async ({
  browser,
  page,
}) => {
  const scope = await isolated(page);
  await loginUX(page, 'zhang');
  await page.waitForLoadState('networkidle');
  const before = await scope();
  expect(before.status()).toBe(200);
  const active = await before.json();
  expect(active.items).toMatchObject([{ itemId: 'view', objectId: 'river' }]);
  const admin = await browser.newPage({ locale: 'zh-CN' });
  try {
    await isolated(admin);
    await enterGroup(admin);
    await admin.goto(`${origin}/app/permission/role`);
    await rowAction(
      admin.locator('tr').filter({ hasText: '门店店长' }),
      'members',
    );
    await admin.getByTestId('member-business-4').click();
    await admin.getByTestId('scope-revoke').click();
    await admin.getByTestId('user-reason').fill('工作交接撤回排班范围');
    await admin.getByTestId('member-preview').click();
    await expect(admin.getByTestId('user-impact')).toContainText('滨江店');
    const receipt = admin.waitForResponse((r) =>
      r.url().endsWith('enterprise-users/editor/apply'),
    );
    await admin.getByTestId('user-confirm').click();
    const response = await receipt;
    expect(response.status()).toBe(200);
    await admin.getByTestId('member-business-4').click();
    const history = admin.getByTestId('grant-history');
    await history.locator('summary').click();
    await expect(history).toContainText('已撤销');
    const after = await scope();
    expect(after.status()).toBe(403);
    await page.evaluate(() => {
      localStorage.clear();
      sessionStorage.clear();
    });
    await page.context().clearCookies();
    await page.goto('about:blank');
    await loginUX(page, 'zhang');
    await expect(page.getByTestId('book-limited')).toBeVisible();
    await expect(page.getByTestId('book-switcher')).toHaveCount(0);
  } finally {
    await admin.close();
  }
});
