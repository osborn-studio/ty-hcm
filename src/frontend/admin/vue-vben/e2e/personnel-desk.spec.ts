// 卡 0018 工作台。经办与审批分开登录，使用独立的审批样本。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';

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

// 身份证原件完成展示后才能同意，截图沿用公共遮挡。
async function review(page: Page) {
  await openPage(page, 'workbench/pending');
  await expect(page.getByText('合成审批员').first()).toBeVisible();
  await shot(page, '22-pending');
  await button(page, '处理').first().click();
  await expect(button(page, '同意')).toBeEnabled({ timeout: 20_000 });
  await checkEntry(page);
}

// 只在审批人获权的栏目核对，不输出原件或号码。
async function checkEntry(page: Page) {
  await expect(page.getByText('用工安排和工资')).toBeVisible();
  await expect(page.getByText('工资金额', { exact: true })).toBeVisible();
  await expect(page.getByText('6300.00 元/月', { exact: true })).toBeVisible();
  await expect(page.getByText('证件号码', { exact: true })).toBeVisible();
  await expect(page.getByText('本人已提交', { exact: true })).toBeVisible();
  await expect(page.getByText('照片和材料')).toBeVisible();
  await expect(page.getByText('银行卡号')).toHaveCount(0);
  await shot(page, '24-entry');
  await checkReturn(page);
}

// 取消退回后仍可在原待办上同意。
async function checkReturn(page: Page) {
  await button(page, '退回').click();
  await expect(
    page.getByRole('heading', { name: '退回给经办人' }),
  ).toBeVisible();
  await expect(page.getByText('合并后的影响')).toHaveCount(0);
  await expect(
    page.getByText(
      '退回后，占用的编制会空出来，由经办人修改，或请本人补交后重新提交。',
    ),
  ).toBeVisible();
  await shot(page, '26-return');
  await button(page, '取消').last().click();
  await button(page, '同意').click();
  await expect(
    page.locator('.ant-popover:visible .ant-btn-primary'),
  ).toBeVisible();
  await shot(page, '26-approve');
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
}

// 从本人已办回读，核对同一张入职单。
test('工作台独立审批后回读已办', async ({ page }) => {
  test.skip(process.env.PER_LIFECYCLE !== '1', '避免改变其他组的待办');
  await login(page, 'independent_checker');
  await review(page);
  await expect(button(page, '同意')).toHaveCount(0);
  await openPage(page, 'workbench/handled');
  await expect(page.getByText('合成审批员').first()).toBeVisible();
  await expect(page.getByText('同意', { exact: true }).first()).toBeVisible();
  await shot(page, '28-handled');
  await openPage(page, 'workbench/pending');
  await expect(page.getByRole('status')).toHaveText('现在没有要处理的事');
  await shot(page, '26-empty');
});
