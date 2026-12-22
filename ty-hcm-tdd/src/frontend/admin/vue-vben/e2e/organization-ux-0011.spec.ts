// 组织关联入口只携带可核验的编号，返回时恢复原节点。
import { expect, test } from '@playwright/test';

import { enterGroup, loginUX, origin, setupUX } from './organization-ux.tools';

setupUX();
test.setTimeout(35_000);
test('滨江店查看岗位、关联账号并按原筛选返回', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('keyword').fill('滨江');
  await page.getByTestId('search').click();
  await page.getByTestId('org-node-4').click();
  await page.getByTestId('org-positions').click();
  await expect(page.getByTestId('org-return')).toContainText('滨江店');
  await expect(
    page.getByText('值班经理', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.getByText('人事主管', { exact: true })).toHaveCount(0);
  await page.getByTestId('org-return').click();
  await expect(page.getByTestId('org-path')).toContainText('滨江店');
  await expect(page.getByTestId('keyword')).toHaveValue('滨江');
  await page.getByTestId('org-accounts').click();
  await expect(page.getByTestId('org-return')).toContainText('滨江店');
  await page.getByTestId('org-return').click();
  await expect(page.getByTestId('org-path')).toContainText('滨江店');
});
test('分支用户没有岗位与账号查看入口', async ({ page }) => {
  await loginUX(page, 'pine');
  await page.getByTestId('org-node-4').click();
  await expect(page.getByTestId('org-positions')).toHaveCount(0);
  await expect(page.getByTestId('org-accounts')).toHaveCount(0);
});

test('组织关联角色页仍能回原节点', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('org-node-4').click();
  await page.getByTestId('org-grants').click();
  await expect(page.getByTestId('org-return')).toContainText('滨江店');
  await page.getByTestId('org-return').click();
  await expect(page.getByTestId('org-path')).toContainText('滨江店');
});
