// 只允许显式启动的隔离 Go 联验入口。所有 API 都转发到临时服务。
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { enterGroup, origin, setupUX } from './organization-ux.tools';

setupUX();
test('同一滨江店在 12 月 19 日和 20 日分属不同品牌', async ({ page }) => {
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
  const choose = async (day: string) => {
    const field = page.getByTestId('org-day');
    await field.fill(day);
    await field.press('Tab');
  };
  await page.getByTestId('org-node-4').click();
  await choose('2026-12-19');
  const path = page.getByTestId('org-path');
  await expect(path).toContainText('云松品牌 / 滨江店');
  await expect(page.getByTestId('org-detail')).toContainText('至 2026-12-19');
  await expect(page.getByTestId('org-leader')).toHaveCount(0);
  await choose('2026-12-20');
  await expect(path).toContainText('云溪品牌 / 滨江店');
  await expect(page.getByTestId('org-detail')).toContainText(
    '自 2026-12-20 起',
  );
  await expect(page.getByTestId('org-node-4')).toHaveText(/滨江店/u);
});
