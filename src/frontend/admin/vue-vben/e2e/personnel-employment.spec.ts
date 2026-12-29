// 图 25、41～44。调薪经办、独立审批、执行与回读。
import type { Page } from '@playwright/test';

import { readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';
import { approve, pending, submit } from './personnel/lifecycle';

desktop();

test.skip(process.env.PER_LIFECYCLE !== '1', '需要第二组受权岗位和在职样本');

// 原单当前的职责决定确认按钮，业务日来自公司名册。
async function enterDate(page: Page, day: string) {
  const date = page.locator('.ant-picker:visible input').first();
  await date.click();
  await date.fill(day);
  await date.press('Enter');
  await expect(date).toHaveValue(day);
  await expect(page.locator('.ant-picker-dropdown:visible')).toHaveCount(0);
}

// 图 43 调薪明示原金额和新金额。
async function raise(page: Page, day: string) {
  await page.getByText('调薪', { exact: true }).click();
  const next = new Date(day);
  next.setUTCDate(next.getUTCDate() + 1);
  day = next.toISOString().slice(0, 10);
  await enterDate(page, day);
  await page.locator('input[inputmode=decimal]:visible').fill('7100.00');
  await page.locator('textarea:visible').first().fill('通过岗位技能评定');
  await shot(page, '43-pay');
  await submit(page, '44-send');
}

// 从获权员工详情发起，日期使用名册回传的公司日。
test('详情发起办理异动', async ({ page }) => {
  await login(page);
  const listing = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-daily/list'),
  );
  await openPage(page, 'personnel');
  await button(page, '合成异动员').click();
  const response = await listing;
  const { day } = await response.json();
  await button(page, '办理异动').click();
  await page.getByText('调薪', { exact: true }).waitFor();
  await shot(page, '42');
  await raise(page, day);
});

// 图 25 核对调薪前后值并独立审批。
test('独立审批合成异动员', async ({ page }) => {
  await pending(page, '合成异动员');
  await expect(
    page.getByText('6300.00 元/月', { exact: true }).first(),
  ).toBeVisible();
  await expect(
    page.getByText('7100.00 元/月', { exact: true }).first(),
  ).toBeVisible();
  await approve(page, '合成异动员', '25-pay');
});

// 用隔离服务自己的公司时钟推进一天，不动浏览器或操作系统时钟。
async function nextDay() {
  const root = process.env.PER_RUN;
  if (!root || !/^\/tmp\/per0018\.\w+$/.test(root))
    throw new Error('缺少隔离环境');
  const complete = () =>
    readFile(join(root, 'advanced'), 'utf8').catch(() => undefined);
  if ((await complete()) === '') return;
  await writeFile(join(root, 'next-day'), '', { flag: 'wx' });
  await expect.poll(complete).toBe('');
}

// 在独立账套推进至生效日，按本单执行授权办理。
test('第二组执行确认生效', async ({ page }) => {
  await nextDay();
  await login(page, 'reviewer_second');
  await openPage(page, 'personnel/move');
  await expect(
    page.getByText('合成异动员', { exact: true }).first(),
  ).toBeVisible();
  await expect(button(page, '办理异动')).toHaveCount(0);
  await confirmEffect(page);
});

// 执行人不得因额外查询工资而失去当前单据。
async function confirmEffect(page: Page) {
  let payReads = 0;
  page.on('request', (request) => {
    if (request.url().endsWith('/moves/pay')) payReads++;
  });
  await shot(page, '44-ready');
  await button(page, '确认生效').first().click();
  const modal = page.getByRole('dialog').last();
  const confirm = modal.getByRole('button', { exact: true, name: '确认生效' });
  await expect(confirm).toBeEnabled();
  expect(payReads).toBe(0);
  await shot(page, '44-apply');
  await execute(page);
}

// 回执明确为已执行，不以窗口关闭推断已生效。
async function execute(page: Page) {
  const confirm = page
    .getByRole('dialog')
    .last()
    .getByRole('button', { exact: true, name: '确认生效' });
  const accepted = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await confirm.click();
  const response = await accepted;
  expect(response.status()).toBe(200);
  const result = await response.json();
  expect(result.execution).toBe('APPLIED');
  await expect(confirm).toHaveCount(0);
}

// 经办人重新登录，核对异动列表、花名册及详情里的实际金额。
test('第二组核实调薪生效', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/move');
  await expect(
    page.locator('tr').filter({ hasText: '合成异动员' }).first(),
  ).toContainText('已生效');
  await shot(page, '41-applied');
  await openPage(page, 'personnel');
  await button(page, '合成异动员').first().click();
  await expect(page.getByText('7,100.00 元/月', { exact: true })).toBeVisible();
  await shot(page, '44-roster');
});
