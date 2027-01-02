// 整合模式真实菜单、业务操作和旧路径核对。只在专用本机库使用合成用户。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { rowAction } from './directory-row.tools';
import {
  capture,
  control,
  credential,
  fill,
  isCall,
  panel,
  row,
  account as sampleAccount,
  save,
} from './holo-directory.tools';

// 同一工作进程会复用成员测试的样本，导航用例单独开户。
const account = `nav_${sampleAccount}`;
const url = 'http://127.0.0.1:5674/#';
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 900, width: 1440 },
});
test.setTimeout(180_000);

// 从真实登录页面获取个人菜单，无预装缓存。
async function signIn(page: Page, member = false) {
  const name = member ? account : process.env.PLAT_ADMIN;
  const password = member ? credential : process.env.PLAT_PASSWORD;
  if (!name || !password) throw new Error('缺少本机账号');
  await page.goto(`${url}/auth/login`);
  await page.locator('input').first().fill(name);
  const secret = page.locator('input[type=password]');
  try {
    await secret.fill(password);
  } catch {
    throw new Error('登录控件不可用');
  }
  await secret.press('Enter');
  await expect(page).toHaveURL(
    url + (member ? '/app/workbench' : '/app/opm/org_unit'),
    { timeout: 40_000 },
  );
}

// 进入旧收藏，不能转发旧查询参数。
async function bookmark(page: Page, old: string, target: string) {
  await page.goto(`${url}/hcm/${old}?action=CREATE`);
  await expect(page).toHaveURL(`${url}/app/${target}`);
}

// 打开账号详情，真实回读原有的管理员覆盖状态。
async function accountEntry(page: Page) {
  await bookmark(page, 'accounts', 'opm/user/list');
  const admin = process.env.PLAT_ADMIN;
  if (!admin) throw new Error('缺少用户名');
  const read = page.waitForResponse((r) =>
    r.url().includes('/admin/v1/hcm/administrators'),
  );
  await rowAction(row(page, admin), 'business');
  const response = await read;
  expect(response.status()).toBe(200);
  await expect(control(page, 'business-account')).toBeVisible();
  await capture(page, 'workspace-account');
  await page.keyboard.press('Escape');
  await expect(control(page, 'business-account')).toBeHidden();
}

// 普通账号未获权，不允许使用管理员收藏。
async function newAccount(page: Page) {
  await control(page, 'create').click();
  await fill(page, 'username', account);
  await fill(page, 'realname', '兼容入口查验');
  await fill(page, 'password', credential);
  await save(page, 'users');
}

// 从旧角色入口读取一份业务上限，不能向企业角色页提交旧创建写入。
async function roles(page: Page) {
  await bookmark(page, 'roles', 'permission/role');
  const check = page.waitForResponse((r) =>
    r.url().includes('/admin/v1/hcm/allocations'),
  );
  await rowAction(row(page, '管理层'), 'business');
  const response = await check;
  expect(response.status()).toBe(200);
  await capture(page, 'workspace-limit');
  await page.keyboard.press('Escape');
}

// 旧地址与新菜单共享当前授权，浏览器未产生任何旧的创建命令。
test('管理动作复用、旧入口及无权收藏', async ({ browser, page }) => {
  const oldWrites: string[] = [];
  page.on('request', (req) => {
    if (req.method() === 'POST' && req.url().includes('/admin/v1/hcm/'))
      oldWrites.push(new URL(req.url()).pathname);
  });
  await signIn(page);
  await accountEntry(page);
  await newAccount(page);
  await roles(page);
  const read = page.waitForResponse((r) => isCall(r, 'GET', 'hcm/my-scopes'));
  await bookmark(page, 'home', 'workbench');
  const response = await read;
  expect(response.status()).toBe(200);
  await control(page, 'shortcut-users').click();
  await expect(panel(page)).toBeVisible();
  expect(oldWrites).toEqual([]);
  await denied(browser);
});

// 新会话重开旧链接，权限回退只进入个人视图。
async function denied(browser: import('@playwright/test').Browser) {
  const member = await browser.newPage();
  try {
    await signIn(member, true);
    await bookmark(member, 'accounts', 'workbench');
    await bookmark(member, 'roles', 'workbench');
    await member.reload();
    await expect(control(member, 'no-access')).toBeVisible();
    await expect(panel(member)).toHaveCount(0);
    await expect(control(member, 'shortcut-users')).toHaveCount(0);
    await capture(member, 'workspace-denied');
  } finally {
    await member.context().close();
  }
}
