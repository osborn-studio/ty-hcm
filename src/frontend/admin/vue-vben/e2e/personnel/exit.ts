// 图45～48，普通离职、改期及已离职更正共用同一套正式办理步骤。
import type { Locator, Page } from '@playwright/test';

import { expect } from '@playwright/test';

import { button, login, openPage, shot } from './browser';
import { approve, pending } from './lifecycle';

// 从获权员工候选中取指定工作，日期按账套入职日。
export async function start(page: Page, name: string) {
  await login(page);
  await openPage(page, 'personnel/exit');
  await expect(button(page, '办理离职')).toBeVisible();
  await shot(page, '45');
  await button(page, '办理离职').click();
  const input = page
    .locator('.ant-select-selection-search-input:visible')
    .first();
  await input.fill(name);
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: name })
    .click();
  await expect(page.getByText('现在的情况')).toBeVisible();
  await shot(page, '46-empty');
  await expect(button(page, '添加一项')).toBeVisible();
}

// 用工安排显示本次正式入职的日期，设为最后工作日。
export async function details(page: Page) {
  const day = await page
    .locator('dd')
    .filter({ hasText: /^\d{4}-\d{2}-\d{2}$/ })
    .first()
    .innerText();
  await lastWorkingDay(page, day);
  await page.locator('.ant-select-selector:visible').nth(1).click();
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '个人原因' })
    .click();
  await page
    .locator('.ant-select-dropdown:visible')
    .first()
    .waitFor({ state: 'hidden' });
  await page.locator('textarea:visible').fill('本人申请离职，已核对日期');
  await handover(page);
  await shot(page, '46');
}

// 按公司业务日选择本月日期。
async function lastWorkingDay(page: Page, day: string) {
  await page.locator('.ant-picker-input input:visible').first().click();
  await page.locator(`.ant-picker-cell-in-view[title="${day}"]`).click();
}

// 明确选择一位负责人并保存未完成的交接。
async function handover(page: Page) {
  await button(page, '添加一项').click();
  await page.getByLabel('交接事项').fill('归还工作服');
  await page.locator('td .ant-select-selector').click();
  await page
    .locator('.ant-select-dropdown:visible .ant-select-item-option:visible')
    .filter({ hasText: '合成报到员' })
    .click();
  await page.getByLabel('说明', { exact: true }).fill('与接收人约好归还时间');
}

// 离职送审须回到原列表，核对本人且只有一行。
export async function submitExit(page: Page, name: string, figure: string) {
  await button(page, '提交审批').click();
  await expect(button(page, '确定提交')).toBeEnabled();
  await shot(page, figure);
  const [preview, changed] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/approvals/preview')),
    page.waitForResponse((r) => r.url().endsWith('/approvals/change')),
    button(page, '确定提交').click(),
  ]);
  expect(preview.status()).toBe(200);
  expect(changed.status()).toBe(200);
  await expect(button(page, '确定提交')).toHaveCount(0);
  const row = page.locator('tr.vxe-body--row').filter({ hasText: name });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('审批中');
}

// 以姓名锁定同一行，固定区按表格行标识核对。
export async function exitRow(
  page: Page,
  name: string,
  user = 'unified_member',
) {
  await login(page, user);
  await openPage(page, 'personnel/exit');
  const row = page.locator('tr.vxe-body--row').filter({ hasText: name });
  await expect(row).toHaveCount(1, { timeout: 15_000 });
  return row;
}

// 先按本人待办进入抽屉，再回到已办精确筛选同一事项。
export async function approveChange(
  page: Page,
  name: string,
  title: string,
  figure: string,
) {
  await pending(page, name);
  await expect(page.locator('header h2').filter({ hasText: title })).toHaveText(
    title,
  );
  const [reply] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/approvals/change')),
    approve(page, name, figure),
  ]);
  expect(reply.status()).toBe(200);
  await filterHandled(page, name, title);
}

// 选项每行较高，一屏放不下，没露出来就往下滚一点再找。
async function chooseMatter(page: Page, title: string) {
  await page.locator('.ant-select-selector:visible').first().click();
  const option = page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: title });
  const list = page.locator('.ant-select-dropdown:visible');
  await expect(async () => {
    if ((await option.count()) === 0)
      await list
        .locator('.rc-virtual-list-holder')
        .evaluate((holder) => holder.scrollBy(0, 120));
    await expect(option).toHaveCount(1, { timeout: 300 });
  }).toPass({ timeout: 10_000 });
  await option.click();
}

// 选项按后端中文事项筛选，不能把同一人的原离职当作改动的结果。
async function filterHandled(page: Page, name: string, title: string) {
  await chooseMatter(page, title);
  const [reply] = await Promise.all([
    page.waitForResponse(
      (r) =>
        r.url().endsWith('/approvals/desk') &&
        r.request().postDataJSON().matter === title,
    ),
    button(page, '搜索').click(),
  ]);
  expect(reply.status()).toBe(200);
  const row = page.locator('tr.vxe-body--row').filter({ hasText: name });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText(title);
  await expect(row).toContainText('同意');
}

// 只改这一张单的最后工作日，按原日期加自然日。
export async function later(row: Locator, days = 1) {
  const value = await row
    .getByText(/^\d{4}-\d{2}-\d{2}$/)
    .first()
    .innerText();
  const day = new Date(`${value}T00:00:00Z`);
  day.setUTCDate(day.getUTCDate() + days);
  return day.toISOString().slice(0, 10);
}

// 改期、取消和更正都要写原因，再经过新的预检和送审。
export async function submitChange(page: Page, figure: string) {
  await page.locator('textarea:visible').last().fill('当面核实调整离职安排');
  await sendChange(page, figure);
}

// 替代沿用原来的日期、交接和离职内容，没有要填的，核对说明后直接送审。
export async function submitReplacement(page: Page, figure: string) {
  const dialog = page.getByRole('dialog').last();
  await expect(dialog).toContainText('沿用当前员工、公司、最后工作日');
  await expect(dialog).toContainText('重新独立审批');
  await expect(dialog.locator('textarea,input')).toHaveCount(0);
  await sendChange(page, figure);
}

// 送审成功后弹窗收起，不能只看按钮点过。
async function sendChange(page: Page, figure: string) {
  await shot(page, figure);
  const [changed] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/approvals/change'), {
      timeout: 10_000,
    }),
    button(page, '提交审批').last().click(),
  ]);
  expect(changed.status()).toBe(200);
  await expect(button(page, '提交审批')).toHaveCount(0);
}

// 只有确认动作的人员办结后无权继续查看，原经办人另行回读。
export async function confirmExit(page: Page, name: string) {
  const row = await exitRow(page, name, 'reviewer_second');
  await expect(button(page, '办理离职')).toHaveCount(0);
  await expect(row).toContainText('已过最后工作日，待确认');
  await shot(page, '45-overdue');
  await row.getByRole('button', { name: '确认离职' }).click();
  await expect(page.getByText(`确认${name}已经离职吗？`)).toBeVisible();
  await shot(page, '47-confirm');
  const [changed] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/approvals/change')),
    button(page, '确认离职').last().click(),
  ]);
  expect(changed.status()).toBe(200);
  await expect(row).toHaveCount(0);
}
