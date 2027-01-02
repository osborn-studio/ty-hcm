// 只读验收，任何保存、写入企业策略均不在人工演示库执行。
import { expect, test } from '@playwright/test';

import { rowAction } from './directory-row.tools';
import { enterGroup, origin, setupUX } from './organization-ux.tools';

setupUX();
test('系统管理员按管理能力、业务配置和成员分区核对', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/permission/role`);
  await page
    .locator('tr')
    .filter({ hasText: '系统管理员' })
    .getByTestId('role-detail')
    .first()
    .click();
  const detail = page.getByTestId('role-workspace');
  await expect(detail.getByTestId('role-base')).toContainText('基础管理权限');
  await expect(detail.getByTestId('role-base')).toContainText('管理资格');
  await expect(detail).toContainText('暂未额外授予业务权限');
  await detail.getByTestId('role-show-members').click();
  await expect(page.getByTestId('role-members')).toContainText('交接');
});
test('从组织添加成员只选一次，没核准上限时不能提交', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('org-node-4').click();
  await page.getByTestId('org-grants').click();
  await rowAction(
    page.locator('tr').filter({ hasText: '门店店长' }),
    'members',
  );
  const add = page.getByTestId('member-business-4');
  await expect(add).toHaveText('添加成员');
  await add.click();
  const edit = page.getByTestId('member-editor');
  await expect(edit).toContainText('张三');
  await expect(edit).toContainText('滨江店');
  await expect(edit.getByTestId('user-scope-add')).toHaveCount(0);
  await expect(edit.getByTestId('member-scope-issue')).toBeVisible();
  await expect(edit.getByTestId('member-preview')).toBeDisabled();
});
