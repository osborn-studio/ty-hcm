// 0018 · 从平台登录进入真实发单页面，不替换路由和人员接口。
import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';

desktop();

// 先检查发单资格和入口，再检查各阶段数据是否可读。
test('经办 HR 登录后可为一店发起员工入职', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await expect(button(page, '发起入职')).toBeVisible();
  await expect(
    page.getByText('合成核验员', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.locator('input.ant-input').first()).toBeVisible();
  await shot(page, '10');
  await button(page, '发起入职').click();
  await expect(page.locator('#entry-name')).toBeVisible();
  await shot(page, '11');
});
