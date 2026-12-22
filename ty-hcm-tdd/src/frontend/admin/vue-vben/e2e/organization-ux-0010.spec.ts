// 申请、取消及只读隔离。人工演示企业从不执行写操作。
import { expect, test } from '@playwright/test';

import { enterGroup, loginUX, origin, setupUX } from './organization-ux.tools';

setupUX();
test('组织页无核准件仍可申请，预览不生效且取消不残留', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('org-node-6').click();
  await page.getByTestId('org-rename').click();
  const drawer = page.getByTestId('org-intent');
  await expect(drawer).toContainText('滨江店 / 前厅部');
  await drawer.getByTestId('intent-name').fill('接待部');
  await drawer.getByTestId('intent-reason').fill('演练更名');
  await drawer.getByTestId('intent-preview').click();
  await expect(drawer).toContainText('需独立审批');
  await expect(drawer.getByTestId('intent-confirm')).toHaveCount(0);
  await expect(drawer).toContainText('接待部');
  await drawer.getByTestId('intent-cancel').click();
  await expect(drawer).toBeHidden();
  await expect(page.getByTestId('org-path')).toContainText('前厅部');
  await page.getByTestId('org-add').click();
  await expect(drawer.getByTestId('intent-name')).toHaveValue('');
  await expect(drawer.getByTestId('intent-reason')).toHaveValue('');
  await drawer.getByTestId('intent-cancel').click();
  await page.getByTestId('org-leader').click();
  await drawer.getByTestId('intent-leader').click();
  await expect(page.getByText('张三', { exact: false }).last()).toBeVisible();
});
test('只读与历史日无发起入口', async ({ page }) => {
  await loginUX(page, 'pine');
  await expect(page.getByTestId('org-browser')).toBeVisible();
  await expect(page.getByTestId('org-add')).toHaveCount(0);
  await expect(page.getByTestId('org-leader')).toHaveCount(0);
});
