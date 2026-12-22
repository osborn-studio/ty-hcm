// 只允许显式启动的隔离 Go 联验入口。所有 API 都转发到临时服务。
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { enterGroup, origin, setupUX } from './organization-ux.tools';

setupUX();
test('负责人单项确认、重登、稳定编号和角色不变', async ({ page }) => {
  const api = process.env.UX_WRITE_API;
  if (
    !api ||
    !/^http:\/\/127\.0\.0\.1:\d+$/u.test(api) ||
    Number(new URL(api).port) < 10_000
  )
    throw new Error('需要独立临时服务');
  await page.context().route('**/admin/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const response = await route.fetch({
      maxRedirects: 0,
      url: api + url.pathname + url.search,
    });
    await route.fulfill({ response });
  });
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('org-node-6').click();
  await page.getByTestId('org-leader').click();
  await page.getByTestId('intent-leader').click();
  await page
    .locator('.ant-select-item-option')
    .filter({ hasText: '张三' })
    .first()
    .click();
  await page.getByTestId('intent-reason').fill('合成测试指定负责人');
  await page.getByTestId('intent-preview').click();
  await expect(page.getByTestId('org-intent')).toContainText('当日直接保存');
  const result = page.waitForResponse((r) => r.url().includes('/intent/apply'));
  await page.getByTestId('intent-confirm').click();
  const resp = await result;
  const body = await resp.json();
  expect(resp.status(), String(body.reason ?? '')).toBe(200);
  expect(body.id).toBe(6);
  await expect(page.getByTestId('org-intent')).toHaveCount(0);
  await page.getByTestId('org-node-6').click();
  await expect(page.getByTestId('org-detail')).toContainText('张三');
  await page.evaluate(() => {
    localStorage.clear();
    sessionStorage.clear();
  });
  await page.context().clearCookies();
  await page.goto('about:blank');
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('org-node-6').click();
  await expect(page.getByTestId('org-detail')).toContainText('张三');
});
