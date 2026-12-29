// 图21 从已有档案真实发单，同公司和跨公司使用相同操作。
import type { Page } from '@playwright/test';

import { expect } from '@playwright/test';

import { button, choose, login, openPage, shot } from './browser';

// 唯一上级已自动带入时也核对本人，多选时只选指定上级。
async function supervisor(page: Page) {
  const field = page
    .locator('.ant-select-selector')
    .filter({ has: page.locator('#entry-supervisor') });
  await field.click();
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '合成上级' })
    .click();
  await expect(field).toContainText('合成上级');
}

// 对照原档后填写新的工作安排，不复用旧工资。
async function rehireTerms(page: Page, day: string, company: string) {
  await expect(page.locator('#entry-name')).toHaveValue('合成返聘员');
  await expect(page.locator('#entry-amount')).toBeEmpty();
  await page.locator('#entry-login').fill('joiner1');
  await choose(page, 'company', company);
  await page.locator('#entry-start').click();
  await page.locator(`.ant-picker-cell[title="${day}"]:visible`).click();
  await choose(page, 'store');
  await choose(page, 'position');
  await supervisor(page);
  // 补齐新工作的用工条件与计薪依据。
  await choose(page, 'employment', '全职');
  await page.locator('#entry-noProbation').check();
  await choose(page, 'payGroup');
  await page.locator('#entry-amount').fill('6250');
  await button(page, '核对本人账号').click();
  await expect(page.getByText(/已核实.*沿用原登录|已核实原账号/)).toBeVisible();
}

// 发单日期采用本次名册实际返回的公司日期。
async function rosterDay(page: Page) {
  await login(page);
  const dayResponse = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-daily/list'),
  );
  await openPage(page, 'personnel');
  const response = await dayResponse;
  expect(response.status()).toBe(200);
  const { day } = await response.json();
  return day;
}

// 原工作保留在历史中，重新入职只发单。
export async function rehire(page: Page, company: string) {
  const day = await rosterDay(page);
  // 必须从原工作进入。
  await page.getByText('已离职', { exact: true }).first().click();
  await expect(button(page, '合成返聘员')).toBeVisible();
  await button(page, '重新入职').click();
  await expect(page.getByText('原来的档案', { exact: true })).toBeVisible();
  await shot(page, '21');
  // 重核新安排后再次确认发单。
  await rehireTerms(page, day, company);
  await button(page, '发给员工填写').click();
  await expect(page.getByText('发给合成返聘员填写吗？')).toBeVisible();
  await button(page, '确认').click();
  await expect(page.locator('#entry-login')).toHaveCount(0);
  await expect(
    page.getByText('合成返聘员', { exact: true }).first(),
  ).toBeVisible();
}
