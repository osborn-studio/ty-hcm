// 最终回归只观察演示企业。关闭提交路径后核查原入口及同一节点的历史。
import { expect, test } from '@playwright/test';

import { enterGroup, loginUX, origin, setupUX } from './organization-ux.tools';

setupUX();
test('单账刷新和重登保留获权分支，直接访问角色页也无法维护', async ({
  page,
}) => {
  await loginUX(page, 'pine');
  await expect(page.getByTestId('org-node-4')).toBeVisible();
  await page.reload();
  await expect(page.getByTestId('org-node-4')).toBeVisible();
  await page.goto(`${origin}/app/permission/role`);
  await page.waitForLoadState('networkidle');
  await expect(page.getByTestId('members')).toHaveCount(0);
  await expect(page.getByTestId('role-detail')).toHaveCount(0);
  await page.evaluate(() => {
    localStorage.clear();
    sessionStorage.clear();
  });
  await page.context().clearCookies();
  await page.goto('about:blank');
  await loginUX(page, 'pine');
  await expect(page.getByTestId('org-node-4')).toBeVisible();
  await expect(page.getByTestId('org-node-5')).toHaveCount(0);
  await expect(page.getByTestId('book-switcher')).toHaveCount(0);
});
test('阻断新预览后保留原核准入口，刷新可读且未提交任何变更', async ({
  page,
}) => {
  await enterGroup(page);
  const org = `${origin}/app/opm/org_unit`;
  await page.goto(org);
  await page.getByTestId('org-node-6').click();
  const detail = page.getByTestId('org-detail');
  await expect(detail).toContainText('上级组织');
  await expect(detail).toContainText('可见下级');
  await expect(detail).toContainText('正在查看');
  await expect(detail).not.toContainText(/新上级|涉及下级|生效日期/u);
  const writes: string[] = [];
  page.on('request', (r) => {
    const path = new URL(r.url()).pathname;
    if (r.method() !== 'GET' && /\/(?:apply|change)$/u.test(path))
      writes.push(path);
  });
  await page.route('**/admin/v1/enterprise-org/intent/preview', (r) =>
    r.abort('failed'),
  );
  await page.getByTestId('org-rename').click();
  await page.getByTestId('intent-name').fill('仅用于失败预览');
  await page.getByTestId('intent-reason').fill('核查原入口');
  const blocked = page.waitForEvent('requestfailed', {
    predicate: (r) => r.url().endsWith('/intent/preview'),
  });
  await page.getByTestId('intent-preview').click();
  await blocked;
  await expect(page.getByTestId('intent-confirm')).not.toBeVisible();
  await page.reload();
  await page.getByTestId('org-node-6').click();
  await expect(page.getByTestId('org-path')).toContainText('滨江店 / 前厅部');
  await page.getByTestId('org-review').click();
  await expect(
    page.locator('.ant-drawer-content:visible').last(),
  ).toBeVisible();
  expect(writes).toEqual([]);
});

// 遗留的创建参数不再重放，仍然可以进入原用户和角色入口。
test('旧链接去掉写入参数，跨标签换账后不能沿用集团菜单', async ({ page }) => {
  await enterGroup(page);
  const commands: string[] = [];
  page.on('request', (r) => {
    if (
      r.method() !== 'GET' &&
      /\/(?:apply|change|users|roles)$/u.test(new URL(r.url()).pathname)
    )
      commands.push(r.method());
  });
  await page.goto(`${origin}/hcm/home?action=CREATE`);
  await expect(page).toHaveURL(`${origin}/app/workbench`);
  await page.goto(`${origin}/hcm/accounts?action=CREATE`);
  await expect(page).toHaveURL(`${origin}/app/opm/user/list`);
  await expect(page.getByText('张三', { exact: true }).first()).toBeVisible();
  await page.goto(`${origin}/hcm/roles?action=CREATE`);
  await expect(page).toHaveURL(`${origin}/app/permission/role`);
  await expect(
    page.getByText('门店店长', { exact: true }).first(),
  ).toBeVisible();
  const other = await page.context().newPage();
  await other.goto(`${origin}/app/workbench`);
  await expect(other.getByTestId('workbench-book')).toContainText('集团总账套');
  await other.getByTestId('book-switcher').click();
  await other.getByTestId('switch-to-2').click();
  await other.getByTestId('switch-confirm').click();
  await expect(other.getByTestId('workbench-book')).toContainText(
    '云松品牌账套',
  );
  await page.bringToFront();
  await page.reload();
  await page.waitForLoadState('networkidle');
  await expect(page.getByTestId('members')).toHaveCount(0);
  await expect(page.getByTestId('role-detail')).toHaveCount(0);
  expect(commands).toEqual([]);
});
