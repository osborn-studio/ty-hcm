// 图 41～48。仅在独立的第二组环境办理异动和离职。

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';

desktop();

test.skip(process.env.PER_LIFECYCLE !== '1', '需要第二组受权岗位和在职样本');

// 图 45 空白区域应提示离职单。
test('图45 暂无离职单', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/exit');
  await expect(page.getByRole('status')).toHaveText('没有符合条件的离职单');
});

// 先核对经办人独立授权的入口和表单。
for (const [route, action, figure] of [
  ['move', '办理异动', 41],
  ['exit', '办理离职', 45],
] as const) {
  test(`第二组${action}`, async ({ page }) => {
    await login(page);
    await openPage(page, `personnel/${route}`);
    await page.waitForLoadState('networkidle');
    await shot(page, String(figure));
    await expect(button(page, action)).toBeVisible();
  });
}
