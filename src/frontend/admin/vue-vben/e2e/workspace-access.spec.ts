// 双会话从真实开户开始，禁止将初始凭据写入快照和证据。
import type { Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { pageName, rowAction } from './directory-row.tools';
import {
  capture,
  control,
  evidence,
  fill,
  find,
  isCall,
  paths,
  row,
  sample,
} from './holo-directory.tools';

const host = 'http://127.0.0.1:5679/#';
const endpoint = 'enterprise-users/editor';
const prefix = 'enterprise-access/';
const username = `direct_${sample}`;
const secret = randomUUID();
const name = `直授验收-${sample}`;
const view = '考勤异常核对';
const exportItem = '下载考勤核对单';
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 990, width: 1440 },
});
test.setTimeout(210_000);

// 从真实登录选账进入，普通员工只由个人授权取得一个账套。
async function sign(page: Page, manager = true) {
  const user = manager ? process.env.PLAT_ADMIN : username;
  const pass = manager ? process.env.PLAT_PASSWORD : secret;
  if (!user || !pass) throw new Error('联验身份缺失');
  page.setDefaultTimeout(14_000);
  await page.goto(`${host}/auth/login`);
  await page.locator('input').first().fill(user);
  const field = page.locator('input[type=password]');
  try {
    await field.fill(pass);
  } catch {
    throw new Error('登录控件异常');
  }
  const response = page.waitForResponse((r) => isCall(r, 'POST', 'login'));
  await field.press('Enter');
  const checked = await response;
  expect(checked.status()).toBe(200);
  if (manager) await control(page, 'book-1').click();
  await expect(control(page, 'workbench-book')).toBeVisible({
    timeout: 25_000,
  });
}

async function choose(page: Page, field: string, text: string) {
  const box = control(page, field);
  await box.click();
  const menu = page.locator('.ant-select-dropdown:visible').last();
  await menu
    .locator('.ant-select-item-option-content')
    .filter({ hasText: text })
    .first()
    .click();
  const combo = box.locator('input[role=combobox]');
  if ((await combo.getAttribute('aria-expanded')) === 'true')
    await combo.press('Escape'); // 只收菜单，Tab 按规定留在菜单里
  await expect(menu).toBeHidden();
}

// 仅绑定核准人员，无角色、通用岗位和业务分配。
async function register(page: Page) {
  const person = process.env.ACCESS_PERSON;
  if (!person) throw new Error('缺少独立核准人员');
  await page.goto(host + paths.users);
  await expect(pageName(page)).toHaveText('用户管理');
  await control(page, 'create').click();
  await fill(page, 'username', username);
  await fill(page, 'realname', name);
  await fill(page, 'password', secret);
  await page.locator('[data-identity=BIND]').click();
  await choose(page, 'user-person', person);
  await control(page, 'user-reason').fill('个人授权联验');
  await post(page, 'save', `${endpoint}/preview`);
  const accepted = await post(page, 'user-confirm', `${endpoint}/apply`);
  await expect(control(page, 'user-confirm')).toBeHidden();
  const receipt = await accepted.json();
  const id = receipt.id as number;
  await find(page, 'users', name);
  const panel = page.waitForResponse((r) => isCall(r, 'GET', `${prefix}panel`));
  await rowAction(row(page, name), 'access-detail');
  const checked = await panel;
  expect(checked.status()).toBe(200);
  await expect(control(page, 'access-current')).toBeVisible({
    timeout: 15_000,
  });
  return id;
}

// 确认 HTTP 状态与页面成功提示一致。
async function post(page: Page, button: string, path: string) {
  const next = page.waitForResponse((r) => isCall(r, 'POST', path));
  await control(page, button).click();
  const response = await next;
  expect(response.status(), path).toBe(200);
  return response;
}

// 明确模拟的是指定账号，响应中禁止携带正文或可下载数据。
async function simulate(page: Page, title: string, allowed: boolean) {
  await choose(page, 'simulation-case', title);
  const result = await post(page, 'simulation-run', `${prefix}simulate`);
  const d = await result.json();
  expect(d.allowed === true).toBe(allowed);
  expect(d.auditId).toBeTruthy();
  expect(d.text).toBeUndefined();
  expect(d.content).toBeUndefined();
  await expect(control(page, 'simulation-result')).toBeVisible();
  await control(page, 'simulation-result').scrollIntoViewIfNeeded();
}

// 二次确认后必须刷新最新版本，禁止直接沿用预览。
async function change(page: Page, reason: string) {
  await control(page, 'direct-reason').fill(reason);
  await post(page, 'direct-preview', `${prefix}preview`);
  await expect(control(page, 'direct-impact')).toBeVisible();
  const next = page.waitForResponse((r) => isCall(r, 'GET', `${prefix}panel`));
  await post(page, 'direct-confirm', `${prefix}apply`);
  const checked = await next;
  expect(checked.status()).toBe(200);
  await expect(control(page, 'direct-impact')).toBeHidden();
  await expect(control(page, 'access-current')).toBeVisible();
}

// 通过原有核准范围实际保存单笔直授。
async function grant(page: Page, item: string) {
  await choose(page, 'direct-item', item);
  await choose(page, 'direct-object', '滨江店');
  const today = new Date();
  const next = new Date(today.getTime() + 3_600_000);
  const local = (d: Date) =>
    new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString();
  await control(page, 'direct-until').fill(local(next).slice(0, 16));
  await control(page, 'direct-date-from').fill(local(today).slice(0, 10));
  await control(page, 'direct-date-to').fill(local(next).slice(0, 10));
  await change(page, `支援门店 · ${item}`);
  await expect(control(page, 'access-current')).toContainText(item);
}

// 文件下载以浏览器保存的字节核对，不能用按钮可见代替。
async function download(page: Page) {
  await control(page, 'my-access-refresh').click();
  const files = page.getByTestId('my-case');
  await expect(files).toHaveCount(2);
  const event = page.waitForEvent('download');
  await post(page, 'download-case', `${prefix}use`);
  const file = await event;
  expect(file.suggestedFilename()).toBe('attendance-35.txt');
  expect(await readFile(await file.path(), 'utf8')).toBe(
    '合成核对单 205963 / 门店 35',
  );
  await capture(page, 'download');
}

// 撤销之后旧页面上的按钮也必须被实际拒绝。
async function revoke(manager: Page, member: Page) {
  const record = manager
    .getByTestId('direct-record')
    .filter({ hasText: exportItem });
  await record.getByTestId('direct-revoke').click();
  await change(manager, '已结束下载任务');
  await simulate(manager, '核对单下载', false);
  const next = member.waitForResponse((r) => isCall(r, 'POST', `${prefix}use`));
  await control(member, 'download-case').click();
  const checked = await next;
  expect(checked.status()).toBe(403);
  await control(member, 'my-access-refresh').click();
  await expect(member.getByTestId('my-case')).toHaveCount(1);
  await expect(control(member, 'download-case')).toBeHidden();
  await capture(manager, 'revoked');
}

// 员工只能看尾号。原值与受控下载必须独立核验。
async function readMember(page: Page) {
  await sign(page, false);
  await expect(page.getByTestId('my-case')).toHaveCount(1);
  await post(page, 'use-case', `${prefix}use`);
  await expect(control(page, 'case-text')).toHaveText('合成考勤卡尾号 0928');
  await expect(page.locator('.ant-notification-notice')).toHaveCount(0, {
    timeout: 10_000,
  });
  await capture(page, 'my-access');
}

test('无角色成员 · 预览与模拟 · 五维访问和撤回下载', async ({
  browser,
  page,
}) => {
  await sign(page);
  const user = await register(page);
  await simulate(page, '尾号', false);
  await grant(page, view);
  await simulate(page, '尾号', true);
  await simulate(page, '原值', false);
  await capture(page, 'simulation');
  const isolated = await browser.newContext({
    locale: 'zh-CN',
    viewport: { height: 990, width: 1440 },
  });
  try {
    const member = await isolated.newPage();
    await readMember(member);
    await grant(page, exportItem);
    await download(member);
    await revoke(page, member);
    await evidence({ user });
  } finally {
    await isolated.close();
  }
});
