// 图 38～39。两份档案在不同公司任职，核实保留工号与本人原件。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';
import { approve, executePair, pending } from './personnel/lifecycle';

desktop();
test.skip(process.env.PER_LIFECYCLE !== '1', '需要第二组跨公司同卡样本');

// 从获权花名册选两档，保留乙档。
async function choosePair(page: Page) {
  await openPage(page, 'personnel');
  await button(page, '合成归档甲').click();
  await page.getByRole('button', { name: /更多\s*﹀/ }).hover();
  await page.getByText('合并重复档案', { exact: true }).first().waitFor();
  await shot(page, '39-more');
  await page.getByText('合并重复档案', { exact: true }).first().click();
  const search = page.locator('.ant-input-search:visible input').last();
  await search.fill('合成归档乙');
  await search.press('Enter');
  await page
    .getByRole('button', { name: /合成归档乙.*NT00001/ })
    .last()
    .click();
  await page.getByRole('radio', { name: /NT00001/ }).check();
  await page
    .locator('textarea:visible')
    .last()
    .fill('重复建立档案，经核实为同一人');
  await shot(page, '38-compare');
}

// 同意申请前先在经办页逐档核实。
async function verifyPair(page: Page) {
  const open = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-records/open'),
  );
  await button(page, '核对两份档案').click();
  const response = await open;
  expect(response.status()).toBe(200);
  await expect(page.getByText('正确的证件号码')).toBeVisible();
  const verify = page.getByRole('switch', { name: '已核实本人和归属' });
  await verify.first().click();
  await verify.last().click();
  await page.getByRole('switch', { name: '原证件号码正确' }).last().click();
  const choices = page.getByRole('radio', { disabled: false });
  await expect(choices).toHaveCount(3);
  await choices.nth(1).check();
  await shot(page, '38-verify');
}

// 双方核实完毕后再送审。
test('第二组合并档案提交审批', async ({ page }) => {
  await login(page);
  await choosePair(page);
  await verifyPair(page);
  await button(page, '提交审批').click();
  await expect(page.getByText('确定把两份档案合并吗？')).toBeVisible();
  await shot(page, '39-confirm');
  await button(page, '确定提交').click();
  await expect(page.getByText('已提交审批').first()).toBeVisible();
});

// 终审不能沿用经办人的核验结论。
test('第二组独立审批合并档案', async ({ page }) => {
  await pending(page, '合并档案');
  const verify = page.getByRole('checkbox', { name: '已独立核实这份档案' });
  await expect(verify).toHaveCount(2);
  await expect(button(page, '同意')).toHaveCount(0);
  await verify.first().check();
  await verify.last().check();
  await page.getByRole('checkbox', { name: '这份证件号码正确' }).last().check();
  await approve(page, '合并档案', '38-approved');
});

// 独立审批人收到本次合并的执行授权后，从已办查看并确认。
test('第二组已办确认合并生效', async ({ page }) => {
  await executePair(page);
});

// 两份工作都保留，详情提供原单拆回入口。
test('第二组确认合并后花名册与详情', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成归档乙').first().waitFor();
  await shot(page, '39-roster');
  await button(page, '合成归档乙').first().click();
  const more = page.getByRole('button', { name: /更多\s*﹀/ });
  await more.hover();

  await expect(
    page.getByText('撤销误合并', { exact: true }).first(),
  ).toBeVisible();
  await expect(
    page.getByText('ST00001', { exact: true }).first(),
  ).toBeVisible();
  await shot(page, '39-split-entry');
  await page.getByRole('tab', { name: '合成乙公司' }).click();
  await expect(
    page.getByText('NT00001', { exact: true }).first(),
  ).toBeVisible();
  await shot(page, '39-other');
});

// 两个工号使用同一条件查询，检查本次请求结束后的唯一结果。
async function findMerged(page: Page, number: string) {
  const search = page.getByPlaceholder('请输入姓名或工号');
  await search.fill(number);
  const done = page.waitForResponse(
    (r) =>
      r.url().endsWith('/enterprise-personnel-daily/list') &&
      r.request().postDataJSON().search === number,
  );
  await button(page, '搜索').click();
  const result = await done;
  expect(result.status()).toBe(200);
  await expect(page.getByText('在职 1 人', { exact: true })).toBeVisible();
  await expect(button(page, '合成归档乙')).toHaveCount(1);
  await expect(button(page, '合成归档甲')).toHaveCount(0);
  await shot(page, `37-${number}`);
}

// 现档需同时接受两家原工号检索，不能仅在无筛选的详情内切换。
test('两份原工号都能查到合并后的现档', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成归档乙')).toHaveCount(1);
  for (const number of ['ST00001', 'NT00001']) {
    await findMerged(page, number);
  }
});
