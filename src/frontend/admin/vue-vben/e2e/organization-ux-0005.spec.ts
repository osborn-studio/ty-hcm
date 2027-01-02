// 切换只经过原会话服务，取消保留现有页面与输入。
import { expect, test } from '@playwright/test';

import { loginUX, origin, setupUX } from './organization-ux.tools';

setupUX();
test('多账说明、取消、切换与刷新后只展示当前授权', async ({ page }) => {
  await loginUX(page);
  const list = page.getByTestId('book-page');
  await expect(list).toContainText('人力资源 · 云松品牌');
  await expect(list).not.toContainText(/#\d+/u);
  await page.getByTestId('book-1').click();
  await expect(page.getByTestId('workbench-book')).toContainText('集团总账套');
  await expect(page.getByTestId('shortcut-books')).toContainText('系统设置');
  await page.goto(`${origin}/app/opm/org_unit`);
  await expect(page.locator('body')).toContainText('西湖店');
  const query = page.getByTestId('keyword');
  await query.fill('尚未提交的条件');
  const top = page.getByTestId('book-switcher');
  await top.click();
  await page.getByTestId('switch-to-2').click();
  await expect(page.locator('.ant-modal-content')).toContainText('尚未保存');
  await page.getByTestId('switch-cancel').click();
  await expect(query).toHaveValue('尚未提交的条件');
  await top.click();
  await page.getByTestId('switch-to-2').click();
  await page.getByTestId('switch-confirm').click();
  await expect(page.getByTestId('workbench-book')).toContainText(
    '云松品牌账套',
    { timeout: 15_000 },
  );
  await expect(page.getByTestId('shortcut-books')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText('当前账号未获管理权限');
  await page.reload();
  await expect(page.getByTestId('workbench-book')).toContainText(
    '云松品牌账套',
  );
  await page.goto(`${origin}/app/opm/org_unit`);
  await expect(page.locator('body')).toContainText('滨江店');
  await expect(page.locator('body')).not.toContainText('西湖店');
});
test('单账直接进入，工作台不误报管理资格且旧路由可达', async ({ page }) => {
  await loginUX(page, 'pine');
  await expect(page.locator('body')).toContainText('滨江店');
  await expect(page.getByTestId('book-switcher')).toHaveCount(0);
  await page.goto(`${origin}/app/workbench`);
  await expect(page.getByTestId('workbench-book')).toContainText(
    '云松品牌账套',
  );
  await expect(page.locator('body')).not.toContainText('当前账号未获管理权限');
  await expect(page.getByTestId('shortcut-books')).toHaveCount(0);
  await page.goto(`${origin}/app/books`);
  await expect(page.getByTestId('book-current')).toBeVisible();
});
test('没有候选时先看我的资料，业务页面仍回选账页，无管理入口', async ({
  page,
}) => {
  await loginUX(page, 'zhang');
  await expect(page).toHaveURL(/#\/app\/my-profile$/u);
  await expect(page.locator('body')).toContainText(
    '这个账号还没有对应的员工档案',
  );
  await page.goto(`${origin}/app/workbench`);
  await expect(page.getByTestId('book-limited')).toBeVisible();
  await expect(page.getByTestId('book-switcher')).toHaveCount(0);
  await expect(page.getByTestId('book-open')).toHaveCount(0);
});
