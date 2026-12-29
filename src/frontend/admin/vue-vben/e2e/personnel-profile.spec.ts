// 图 38～40。经办人从花名册进入，修改后刷新并回读详情。
import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';

desktop();

// 只在合成库上直接修改手机号。
test('员工资料修改手机号后回读详情', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成上级').click();
  await button(page, '修改手机号').click();
  await expect(page.getByText(/^\*?\s*新手机号$/)).toBeVisible();
  await shot(page, '40-phone');
  const modal = page.getByRole('dialog').last();
  const phone = `1380000${String(Date.now()).slice(-4)}`;
  await modal.locator('input.ant-input').first().fill(phone);
  await modal.locator('input.ant-input').last().fill('本人申请更换联系方式');
  await button(page, '保存').click();
  await expect(page.getByText('手机号已修改').first()).toBeVisible();
  await page.reload();
  await button(page, '合成上级').click();
  await expect
    .poll(() => page.getByText(`+86${phone}`, { exact: true }).count())
    .toBe(1);
});
