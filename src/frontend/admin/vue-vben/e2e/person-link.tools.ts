// 账号对应员工的共用步骤：一位系统管理员提交，另一位在自己的窗口核对。只用在隔离实例和合成数据上。
import type { Browser, Page } from '@playwright/test';

import process from 'node:process';

import { expect } from '@playwright/test';

import { pageName } from './directory-row.tools';
import { control, edit, find, isCall, paths } from './holo-directory.tools';

const links = 'enterprise-users/links';

// 要对应的一对：哪个账号、哪个人。
export interface LinkPair {
  person: string; // 核准人员的标识，合成姓名里带着它
  realname: string; // 账号显示名
}

// 两位管理员在同一个隔离实例里用同一个随机口令，只从环境读取。
function reviewer() {
  const { PLAT_PASSWORD: password, PLAT_REVIEWER: username } = process.env;
  if (!username || !password)
    throw new Error('缺少第二位系统管理员，对应员工办不成');
  return { password, username };
}

// 打开用户管理，等标题换过来再操作。
async function users(page: Page, origin: string) {
  await page.goto(`${origin}/#${paths.users}`);
  await expect(pageName(page)).toHaveText('用户管理');
}

// 点按钮并等它对应的接口成功。
async function send(page: Page, button: string, action: string) {
  const next = page.waitForResponse((r) =>
    isCall(r, 'POST', `${links}/${action}`),
  );
  await control(page, button).click();
  const response = await next;
  expect(response.status(), action).toBe(200);
}

// 从用户详情读这个账号现在对应谁，看完关上。
async function shows(page: Page, pair: LinkPair, text: string) {
  await find(page, 'users', pair.realname);
  await edit(page, pair.realname);
  await expect(control(page, 'user-business')).toContainText(
    `关联人员 · ${text}`,
  );
  await control(page, 'cancel').click();
  await expect(control(page, 'user-business')).toBeHidden();
}

// 第一位管理员从用户详情提交，人从还没有档案的名单里找。
async function submit(page: Page, pair: LinkPair) {
  await find(page, 'users', pair.realname);
  await edit(page, pair.realname);
  await control(page, 'link-open').click();
  await control(page, 'link-submit')
    .getByText('还没有档案的人', { exact: true })
    .click();
  await control(page, 'link-query').fill(pair.person);
  await control(page, 'link-search').click();
  // 查到的只能是这一个人。
  const found = page.locator('[data-testid="link-person"]:visible');
  await expect(found).toHaveCount(1);
  await expect(found).toContainText(pair.person);
  await found.locator('label').click();
  await control(page, 'link-reason').fill('隔离联验，开通账号');
  await control(page, 'link-next').click();
  await send(page, 'link-send', 'submit');
  await expect(control(page, 'link-done')).toContainText('已提交');
}

// 提交人在清单里只能撤回自己的，看不到通过。
async function waits(page: Page, pair: LinkPair) {
  await control(page, 'link-view').click();
  const row = page
    .locator('[data-testid="link-row"]:visible')
    .filter({ hasText: pair.realname });
  await expect(row).toHaveCount(1);
  await expect(row.getByTestId('link-withdraw')).toBeVisible();
  await expect(row.getByTestId('link-approve')).toHaveCount(0);
}

// 第二位管理员登录并停在用户管理。
async function enter(page: Page, origin: string) {
  const { password, username } = reviewer();
  page.setDefaultTimeout(15_000);
  await page.goto(`${origin}/#/auth/login`);
  await page.locator('input').first().fill(username);
  const field = page.locator('input[type=password]');
  // 填不进去时只说控件不可用，不带出口令。
  await field.fill(password).catch(() => {
    throw new Error('登录控件异常');
  });
  const reply = page.waitForResponse((r) => isCall(r, 'POST', 'login'));
  await field.press('Enter');
  const response = await reply;
  expect(response.status()).toBe(200);
  // 第二位管理员和第一位一样管着全部账套，也要先选总账套。
  await control(page, 'book-1').click();
  await expect(control(page, 'workbench-book')).toBeVisible({
    timeout: 25_000,
  });
  await users(page, origin);
}

// 第二位管理员核对后通过。合成账号的显示名和姓名不同，要先勾选。
async function approve(page: Page, pair: LinkPair) {
  await control(page, 'links-open').click();
  const row = page
    .locator('[data-testid="link-row"]:visible')
    .filter({ hasText: pair.realname });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText(pair.person);
  await row.getByTestId('link-approve').click();
  await control(page, 'link-decision').locator('.link-accept').click();
  await send(page, 'link-confirm', 'approve');
}

/** 由两位管理员给账号对上人。提交后还没有对应，通过后才对上。page 是第一位管理员的窗口。 */
export async function linkPerson(browser: Browser, page: Page, pair: LinkPair) {
  const { origin } = new URL(page.url());
  await users(page, origin);
  await submit(page, pair);
  await waits(page, pair);
  await page.reload();
  await shows(page, pair, '未关联');
  // 两个人各用自己的窗口，不共享登录。
  const context = await browser.newContext({ locale: 'zh-CN' });
  try {
    const second = await context.newPage();
    await enter(second, origin);
    await approve(second, pair);
  } finally {
    await context.close();
  }
  await page.reload();
  await shows(page, pair, pair.person);
}
