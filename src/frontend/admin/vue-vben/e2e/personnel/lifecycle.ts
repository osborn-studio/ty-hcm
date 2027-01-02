// 第二组经办、独立审批和回读步骤。
import type { Page, Response } from '@playwright/test';

import { readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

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
  const submitted = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await button(page, '确定提交').click();
  await submittedMove(page, await preview, await submitted);
}

// 独立核对两次请求和列表进度，避免仅凭弹窗关闭判定成功。
async function submittedMove(
  page: Page,
  response: Response,
  changed: Response,
) {
  expect(response.status()).toBe(200);
  expect(changed.status()).toBe(200);
  const receipt = await changed.json();
  expect(receipt.state).toBe('PENDING');
  await expect(button(page, '确定提交')).toHaveCount(0);
  await expect(page).toHaveURL(/\/personnel\/move$/);
  await expect(
    page.locator('tr').filter({ hasText: '合成异动员' }).first(),
  ).toContainText('审批中');
  await shot(page, '41-after');
}

// 普通列和固定操作列分区渲染，使用同一行标识匹配处理按钮。
export async function pending(
  page: Page,
  name: string,
  role = 'independent_checker',
) {
  await login(page, role);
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
  // 提交中按钮会转圈、读不出“同意”。等到办成的提示再离开，已办里才有这一条。
  await expect(
    page
      .locator('.ant-notification-notice')
      .getByText('已办理', { exact: true })
      .first(),
  ).toBeVisible({ timeout: 15_000 });
  await expect(button(page, '同意')).toHaveCount(0);
  await openPage(page, 'workbench/handled');
  // 退回重送后保留原退回行，单独核对本次同意，不能按已办顺序猜测。
  const handled = page.locator('tr').filter({ hasText: name });
  if (name === '姓名证件更正' && figure === '40-审批') {
    await expect(handled.filter({ hasText: '退回' }).first()).toBeVisible();
    await expect(handled.filter({ hasText: '同意' }).first()).toBeVisible();
  } else await expect(handled.first()).toContainText('同意');
  await shot(page, `${figure}-handled`);
}

// 用隔离服务自己的公司时钟推进一天，不动浏览器或操作系统时钟。
export async function nextDay() {
  const root = process.env.PER_RUN;
  if (!root || !/^\/tmp\/per0018\.\w+$/.test(root))
    throw new Error('缺少隔离环境');
  const complete = () =>
    readFile(join(root, 'advanced'), 'utf8').catch(() => undefined);
  if ((await complete()) === '') return;
  await writeFile(join(root, 'next-day'), '', { flag: 'wx' });
  await expect.poll(complete).toBe('');
}

// 合并和撤销合并均须由获准执行者回读并确认本人最新已办。
export async function executePair(page: Page, title = '合并档案') {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/handled');
  const row = page.locator('tr[rowid]').filter({ hasText: title }).first();
  const id = await row.getAttribute('rowid');
  await page
    .locator(`tr[rowid="${id}"]`)
    .getByRole('button', { name: /查\s*看/ })
    .first()
    .click();
  await applyPair(page);
}

// 两种单据都需核对本次确认的实际落地回执。
async function applyPair(page: Page) {
  await button(page, '确认生效').click();
  const done = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
  const response = await done;
  expect(response.status()).toBe(200);
  const result = await response.json();
  expect(result.execution).toBe('APPLIED');
  await expect(button(page, '确认生效')).toHaveCount(0);
}

// 事项筛选传中文标题，核对同路由下的具体单据方向，不能混入其他事项。
export async function filterHandled(page: Page, matter: string, kind: string) {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/handled');
  await chooseMatter(page, matter);
  const filtered = page.waitForResponse(
    (r) =>
      r.url().endsWith('/approvals/desk') &&
      r.request().postDataJSON()?.matter === matter,
  );
  await button(page, '搜索').click();
  const response = await filtered;
  expect(response.status()).toBe(200);
  const { items } = await response.json();
  expect(
    items.map((item: { documentKind: string }) => item.documentKind),
  ).toEqual([kind]);
  const matches = page.locator('tr[rowid]').filter({ hasText: matter });
  await expect(matches.first()).toBeVisible();
  await shot(page, `28-已办筛选-${matter}`);
}

// 先等已办首屏稳定，在查询区选择事项。末尾选项通过滚动虚拟列表显示。
async function chooseMatter(page: Page, matter: string) {
  await page.locator('tr[rowid]').filter({ hasText: matter }).first().waitFor();
  const query = page
    .locator('section')
    .filter({ has: button(page, '搜索') })
    .last();
  await query.locator('.ant-select:visible').first().click();
  const list = page.locator('.ant-select-dropdown:visible');
  await expect(list).toBeVisible();
  const target = list
    .locator('.ant-select-item-option')
    .getByText(matter, { exact: true });
  if (!(await target.isVisible())) {
    await list.hover();
    await page.mouse.wheel(0, 500);
  }
  await target.click();
}
