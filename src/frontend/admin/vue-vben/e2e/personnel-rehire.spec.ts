// 0018 图21 返聘全程。甲乙两家公司分别从独立的昨日离职档案开始。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { fillReturning, returningCard } from './personnel/applicant';
import { button, desktop, login, openPage, shot } from './personnel/browser';
import { rehire, review, rosterDay, verifyAgain } from './personnel/rehire';

desktop();
// 同一人返回甲公司沿用旧号，首次到乙公司分配乙公司的第一个正式工号。
const target = process.env.PER_REHIRE_COMPANY;
const company = target === 'co2' ? '合成乙公司' : '合成甲公司';
const staff = target === 'co2' ? 'NT00001' : 'ST00001';
const person = '合成返聘员';
const change = process.env.PER_REHIRE_CHANGE_CARD === '1'; // 同银行换卡专项
test.skip(
  process.env.PER_BRANCH_FIXTURE !== '1' ||
    !['co1', 'co2'].includes(target ?? ''),
  '返聘需要独立的两家公司和原账号',
);

// 发单保留原档案。
test('返聘全程 发给原账号', async ({ page }) => {
  await rehire(page, company);
});

// 原账号重新填报。
test(
  change ? '返聘全程 同银行换卡后本人重新提交' : '返聘全程 本人重新提交',
  async ({ page }) => {
    await fillReturning(page, change, company);
  },
);

// 列表按人定位，再按新单独有的动作区分前一份入职记录。
function rows(page: Page) {
  return page.locator('tr.vxe-body--row').filter({ hasText: person });
}

// 不沿用上一次工作的卡号和卡照核验结论。只比较两项的状态，不记录回包。
function cardReview(page: Page, expected: 'PASSED' | 'PENDING') {
  return page.waitForResponse(
    async (response) => {
      if (!response.url().endsWith('/enterprise-personnel-verify/read'))
        return false;
      const body = await response.json();
      const { items } = body.data ?? body;
      return ['bank.number', 'bank.photo'].every((field) =>
        items?.some(
          (row: { item: string; state: string }) =>
            row.item === field && row.state === expected,
        ),
      );
    },
    { timeout: 45_000 },
  );
}

// 重验全部材料后送审。
test('返聘全程 核验送审', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  const pending = cardReview(page, 'PENDING');
  await rows(page)
    .getByRole('button', { name: /^核\s*验$/ })
    .click();
  await expect(page.getByText('核验结果', { exact: true })).toBeVisible();
  await page.waitForLoadState('networkidle');
  await pending;
  await shot(page, '21-verify');
  await Promise.all([cardReview(page, 'PASSED'), verifyAgain(page)]);
  await button(page, '核验通过，提交审批').click();
  await button(page, '确定提交').click();
  await expect(button(page, '撤回审批')).toBeVisible();
});

// 独立审批时只认可本次安排。
test('返聘全程 独立审批', async ({ page }) => {
  await review(page, person);
  await expect(page.getByText('本人已提交', { exact: true })).toBeVisible();
  await expect(page.getByText('6250.00 元/月', { exact: true })).toBeVisible();
  await shot(page, '21-approve');
  await button(page, '同意').click();
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
  await expect(rows(page)).toHaveCount(0);
});

// 原经办亲验本人、证件及当日到岗。
test('返聘全程 查验到岗', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await rows(page).getByRole('button', { name: '确认到岗' }).click();
  await expect(page.getByText('实际到岗日期')).toBeVisible();
  await page
    .locator('[role=dialog]:visible input.ant-input:visible')
    .fill('31');
  await page.getByRole('checkbox', { name: /本人、证件/ }).check();
  await shot(page, '21-arrival');
  await button(page, '已到岗').click();
  await expect(page.getByRole('heading', { name: '已入职' })).toBeVisible();
  await button(page, '返回').click();
});

// 同公司会沿用工号，须同时用状态、入职日期和工资区分新旧工作。
async function inspectJob(page: Page, day: string, current: boolean) {
  const number = current ? staff : 'ST00001';
  const employer = current ? company : '合成甲公司';
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page)).toContainText(employer);
  await expect(rows(page).getByText(number, { exact: true })).toBeVisible();
  await shot(page, current ? '21-current' : '21-former');
  await button(page, person).click();
  const heading = page.locator('header').filter({ hasText: person });
  await expect(heading).toContainText(number);
  await expect(heading).toContainText(current ? '正式' : '已离职');
  const detail = heading.locator('..');
  await expect(detail.getByText(employer, { exact: true })).toBeVisible();
  await expect(detail.getByText(day, { exact: true }).first()).toBeVisible();
  await expect(detail).toContainText(
    current ? '6,250.00 元/月' : '6,300.00 元/月',
  );
  if (current) await checkCard(page);
  await shot(page, current ? '21-new-detail' : '21-old-detail');
}

// 原卡和新卡仅在内存中比较，断言及截图都不显示号码。
async function checkCard(page: Page) {
  const label = page.locator('dt').filter({ hasText: '银行卡号' });
  const value = await label.locator('..').locator('dd').textContent();
  expect(value?.trim() === returningCard(change)).toBe(true);
}

// 清空登录态再打开新工作详情。
test('返聘全程 在职名册和新工作详情', async ({ page }) => {
  const day = await rosterDay(page);
  await expect(
    page.getByRole('button', { exact: true, name: '在职', pressed: true }),
  ).toBeVisible();
  await inspectJob(page, day, true);
});

// 回查前一日已离职的历史工作。
test('返聘全程 保留原工作历史', async ({ page }) => {
  const day = new Date(await rosterDay(page));
  day.setUTCDate(day.getUTCDate() - 1);
  await page.getByText('已离职', { exact: true }).first().click();
  await inspectJob(page, day.toISOString().slice(0, 10), false);
});
