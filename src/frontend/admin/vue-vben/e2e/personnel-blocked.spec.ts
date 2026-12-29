// 0018 · 分离发起与处置账号，只按本次受阻详情办理。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';

desktop();
test.skip(process.env.PER_INTAKE_FIXTURE !== '1', '需启用受阻样本');

// 处置入口只通过当前账号的待办页签打开。
async function blocked(page: Page) {
  await login(page, 'reviewer_resolver');
  await openPage(page, 'workbench/pending');
  await page.getByText('卡住的单据', { exact: false }).first().click();
  await expect(
    page.getByText('为什么卡住', { exact: true }).first(),
  ).toBeVisible();
}

// 与图29相同的桌面宽度下，时长和经办人不能被右侧操作列盖住。
test('图29 桌面受阻列表同屏显示经办人和操作', async ({ page }) => {
  await blocked(page);
  await expect(button(page, '处理').first()).toBeVisible();
  const body = page
    .locator('.vxe-table--main-wrapper .vxe-table--body-wrapper:visible')
    .first();
  await expect(body).toBeVisible();
  await shot(page, '29-columns');
  const overlap = await body.evaluate(
    (node) => node.scrollWidth - node.clientWidth,
  );
  expect(overlap).toBeLessThanOrEqual(1);
});

// 按员工所在行处理，不能误选另一张卡住的单。
async function processTicket(page: Page, name: string) {
  await page.getByPlaceholder('请输入姓名或工号').fill(name);
  await button(page, '搜索').click();
  await expect(button(page, '处理')).toHaveCount(1);
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  const reply = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/approvals/compare'),
  );
  await button(page, '处理').click();
  await expect(page.getByText('处理卡住的单据', { exact: true })).toBeVisible();
  const response = await reply;
  expect(response.status()).toBe(200);
  const { comparison } = await response.json();
  return comparison.actions ?? [];
}

// 二次确认后回读，必须已离开受阻列表。
async function resolved(page: Page, name: string, action: RegExp | string) {
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/approvals/change'),
  );
  await page
    .locator('.ant-modal')
    .getByRole('button', { name: action })
    .click();
  const result = await changed;
  expect(result.status()).toBe(200);
  await expect(page.getByText('处理卡住的单据', { exact: true })).toHaveCount(
    0,
  );
  await expect(page.getByText(name, { exact: true })).toHaveCount(0);
}

// 审批资格恢复后要重查审批人，并由独立账号确认。
test('图29、30、32 卡住的审批重新派给合格人', async ({ page }) => {
  await blocked(page);
  await expect(
    page.getByText('合成审批员', { exact: true }).first(),
  ).toBeVisible();
  await shot(page, '29');
  const actions = await processTicket(page, '合成审批员');
  expect(actions).toContain('REASSIGN');
  await expect(button(page, '换审批人')).toBeEnabled();
  await page
    .locator('textarea:visible')
    .fill('原审批资格已恢复，依据当前规则重新分派');
  await shot(page, '30');
  await button(page, '换审批人').click();
  await expect(page.getByText('交给现在能审批的人？')).toBeVisible();
  await shot(page, '32-reassign');
  await resolved(page, '合成审批员', /^确\s*定$/);
});

// 到岗日解除锁定，恢复查验不等于直接入册。
test('图31、32 解除锁定后恢复查验', async ({ page }) => {
  await blocked(page);
  const actions = await processTicket(page, '合成报到员');
  await expect(page.getByText('实际到岗日被锁').first()).toBeVisible();
  await shot(page, '31');
  expect(actions).toContain('RESTORE');
  await expect(button(page, '恢复查验')).toBeEnabled();
  await button(page, '恢复查验').click();
  await expect(
    page.getByText('恢复到岗查验，按实际日期重新送审？'),
  ).toBeVisible();
  await shot(page, '32-restore');
  await resolved(page, '合成报到员', '恢复查验');
});

// 原经办人重新打开名册，重派和恢复查验都不能让员工提前在职。
test('受阻处置后回查在职和待入职', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(page.getByText(/合成报到员|合成审批员/)).toHaveCount(0);
  await page.getByText('待入职', { exact: true }).first().click();
  for (const name of ['合成审批员', '合成报到员']) {
    await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  }
  await shot(page, '29-after');
});
