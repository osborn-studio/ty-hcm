// 组织观察日与对外名称均按真实响应复核。
import { expect, test } from '@playwright/test';

import { enterGroup, origin, setupUX } from './organization-ux.tools';

setupUX();
test('历史日期、品牌、负责人和正式数字名称按业务日展示', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  const body = page.locator('body');
  await expect(body).toContainText('研发3部');
  await expect(body).toContainText('北京时间');
  await expect(body).toContainText('未配置');
  await page.getByTestId('org-node-5').click();
  await expect(body).toContainText('王欣');
  await page.getByTestId('org-node-8').click();
  await expect(body).toContainText('自 2026-12-20 起长期有效');
  await expect(body).not.toContainText(/Asia\/Shanghai|\bpine\b|\bcreek\b|∞/u);
  const day = page.getByTestId('org-day');
  await day.fill('2026-12-19');
  await day.press('Tab');
  await expect(body).toContainText('研发2部');
  await expect(body).toContainText('2026-11-07 至 2026-12-19');
  await expect(body).not.toContainText('研发3部');
  await page.getByTestId('org-today').click();
  await expect(body).toContainText('研发3部');
});
test('角色普通视图只展示业务名称', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/permission/role`);
  const body = page.locator('body');
  await expect(body).toContainText('门店店长');
  await expect(body).not.toContainText(/platform:admin|hcm:hr|store_lead/u);
});
