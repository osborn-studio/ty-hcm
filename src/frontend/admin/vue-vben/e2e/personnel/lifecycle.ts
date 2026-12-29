// 第二组经办、独立审批和回读步骤。
import type { Page } from '@playwright/test';

import { expect } from '@playwright/test';

import { button, login, openPage, shot } from './browser';

// 在确认前保留对照，送审后核对原单回到列表。
export async function submit(page: Page, figure: string) {
  await button(page, '提交审批').click();
  await expect(button(page, '确定提交')).toBeEnabled();
  await shot(page, figure);
  const preview = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/preview'),
  );
  await button(page, '确定提交').click();
  const response = await preview;
  expect(response.status()).toBe(200);
  await expect(button(page, '确定提交')).toHaveCount(0);
  await expect(page.getByText('审批中', { exact: true }).first()).toBeVisible();
}

// 普通列和固定操作列分区渲染，使用同一行标识匹配处理按钮。
export async function pending(page: Page, name: string) {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  const row = page.locator('tr[rowid]').filter({ hasText: name }).first();
  await expect(row).toBeVisible();
  const id = await row.getAttribute('rowid');
  const entry = page.locator(`tr[rowid="${id}"]`);
  await entry
    .getByRole('button', { name: /处\s*理/ })
    .first()
    .click();
  await expect(page.getByText('处理单据').first()).toBeVisible();
}

// 独立审批后回读同一人的已办记录。
export async function approve(page: Page, name: string, figure: string) {
  await expect(button(page, '同意')).toBeEnabled();
  await shot(page, figure);
  await button(page, '同意').click();
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
  await expect(button(page, '同意')).toHaveCount(0);
  await openPage(page, 'workbench/handled');
  const row = page.locator('tr').filter({ hasText: name }).first();
  await expect(row).toContainText('同意');
  await shot(page, `${figure}-handled`);
}
