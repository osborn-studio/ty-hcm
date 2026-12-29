// 卡 0018 工作台。经办与审批分开登录，使用独立的审批样本。
import { expect, test } from '@playwright/test';

import { desktop, login, openPage, shot } from './personnel/browser';

desktop();

// 暂无办理记录时，工作台不应使用花名册的空白提示。
test('工作台无办理记录时提示单据', async ({ page }) => {
  await login(page);
  await openPage(page, 'workbench/handled');
  await expect(page.getByText('处理日期')).toBeVisible();
  await expect(page.getByRole('status')).toHaveText('还没有办理过的单据');
  await openPage(page, 'workbench/mine');
  await expect(page.getByText('合成审批员').first()).toBeVisible();
  await shot(page, '27-mine');
});
