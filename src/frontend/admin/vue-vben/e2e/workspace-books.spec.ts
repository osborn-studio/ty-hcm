// 0005 只在本机的新开通副本上运行。一组核准组合只用于本轮浏览器联验。
import type { Browser, Page } from '@playwright/test';

import type {
  BookApproval,
  BookList,
  BookOption,
} from '../apps/admin/src/api/generated/hcm/hcm/service/v1';

import process from 'node:process';

import { expect, test } from '@playwright/test';

// 复用通用目录的表单定位与真实回执识别。
import {
  capture,
  control,
  input,
  isCall,
  pick,
  sample,
} from './holo-directory.tools';
import { entry } from './shell.tools';

const origin = 'http://127.0.0.1:5675/#';
const path = `${origin}/app/books`;
// Chrome 真实浏览器，避免录制带凭据的跟踪文件。
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 900, width: 1440 },
});
test.setTimeout(180_000);

// 两个彼此独立的浏览器上下文都走现有账号加密、登录、菜单和权限链。
async function login(page: Page) {
  page.setDefaultTimeout(30_000);
  const { PLAT_ADMIN: admin, PLAT_PASSWORD: password } = process.env;
  if (!admin || !password) throw new Error('缺少专用开账管理员');
  await page.goto(`${origin}/auth/login`);
  await page.locator('input').first().fill(admin);
  const secret = page.locator('input[type=password]');
  try {
    await secret.fill(password);
  } catch {
    throw new Error('登录页无法填写凭据');
  }
  // 不记录提交的登录内容。
  const pending = page.waitForResponse((r) => isCall(r, 'POST', 'login'));
  await secret.press('Enter');
  const response = await pending;
  expect(response.status()).toBe(200);
  await page.waitForURL(/#\/app\//u);
}

// 直接检查真正的候选接口，读取过程中不输出敏感的会话信息。
async function listed(page: Page) {
  const response = await page.waitForResponse((r) => isCall(r, 'GET', 'books'));
  expect(response.status()).toBe(200);
  return (await response.json()) as BookList;
}

// 首次登录应该直达唯一总账套，没有选择步骤。
async function initial(page: Page) {
  await login(page);
  await expect(page).not.toHaveURL(path);
  const loaded = listed(page);
  await page.goto(path);
  const data = await loaded;
  await expect(control(page, 'book-current')).toHaveCount(1);
  expect(data.items).toHaveLength(1);
  expect(data.selectedId).toMatch(/^[1-9]\d*$/u);
  expect(data.openings).toHaveLength(2);
  await capture(page, 'books-01-initial');
  return data;
}

// 只选取服务端下发的核准组织和首管，先核对再开账。
async function review(
  page: Page,
  approval: BookApproval,
  name: string,
  code: string,
) {
  await control(page, 'book-open').click();
  // 页面只写名称，编号在提交时逐项核对。
  const label = `${approval.orgName} · ${approval.adminName}`;
  await pick(page, 'bookApproval', label);
  await input(page, 'book-code').fill(code);
  await input(page, 'book-name').fill(name);
  await control(page, 'book-prepare').click();
  await expect(control(page, 'book-review')).toContainText(name);
  // 核对的是本次组织对应的首管和截止时间。
  const terms = control(page, 'book-terms');
  await expect(terms).toContainText(String(approval.orgName));
  await expect(terms).toContainText(String(approval.adminName));
  // 页面写当地时间，原始时刻留在标签里。
  const until = terms.locator(`time[datetime="${approval.until}"]`);
  await expect(until).toBeVisible();
}

// 确认使用审批原值，回执带真实编号。
async function submit(page: Page, approval: BookApproval) {
  const write = page.waitForResponse((r) => isCall(r, 'POST', 'books'));
  await control(page, 'book-confirm').click();
  const response = await write;
  expect(response.status()).toBe(200);
  const data = response.request().postDataJSON() as Record<string, unknown>;
  // 组织、管理员和期限必须完全匹配原核准。
  const keys = ['approvalId', 'orgId', 'adminId', 'from', 'until'] as const;
  for (const key of keys) {
    expect(data[key]).toBe(approval[key]);
  }
  expect(data.requestKey).toBeTruthy();
  const result = (await response.json()) as BookOption;
  expect(result.id).toMatch(/^[1-9]\d*$/u);
  await expect(control(page, 'book-issued')).toContainText(String(result.name));
  return result;
}

// 每个品牌核准仅使用一次，原选中不变，不向原会话复制新账套权限。
async function openApproved(page: Page, source: BookList, index: number) {
  const approval = source.openings?.[0];
  if (!approval) throw new Error('未读取到本次品牌核准组合');
  const name = `品牌联验${index}-${sample}`;
  await review(page, approval, name, `brand_${sample}_${index}`);
  await capture(page, `books-02-confirm-${index}`);
  const pending = listed(page);
  const result = await submit(page, approval);
  const after = await pending;
  // 每完成一次开账，核准组合应减少一条。
  expect(after.selectedId).toBe(source.selectedId);
  expect(after.items).toHaveLength(index + 1);
  expect(after.openings ?? []).toHaveLength(2 - index);
  expect(
    after.items?.some((row) => row.id === result.id && row.name === name),
  ).toBe(true);
  await expect(control(page, 'book-current')).toBeVisible();
  return { after, result };
}

// 第二个会话必须在选择前停留于账套入口。
async function pendingSelection(page: Page) {
  await login(page);
  await expect(page).toHaveURL(path);
  await expect(control(page, 'book-pending')).toBeVisible();
  await expect(control(page, 'book-current')).toHaveCount(0);
  await expect(control(page, 'book-open')).toHaveCount(0);
  await expect(page.getByText('用户管理', { exact: true })).toHaveCount(0);
  await expect(entry(page, 'user')).toHaveCount(0);
  await capture(page, 'books-03-pending');
}

// 选择后必须重新读取个人会话和账套，不能沿用旧页或仅改选择标签。
async function select(page: Page, row: BookOption, top = false) {
  const selected = page.waitForResponse((r) =>
    isCall(r, 'POST', 'books/select'),
  );
  const profile = page.waitForResponse((r) => isCall(r, 'GET', 'me'));
  const loaded = listed(page);
  await (top
    ? control(page, 'switch-confirm').click()
    : control(page, `book-${row.id}`).click());
  const changed = await selected;
  expect(changed.status()).toBe(200);
  expect(changed.request().postDataJSON()).toEqual({ bookId: row.id });
  // 重建后的个人资料与可选账套来自同一会话。
  const next = await profile;
  expect(next.status()).toBe(200);
  const data = await loaded;
  expect(data.selectedId).toBe(row.id);
  await expect(page).toHaveURL(`${origin}/app/workbench`);
  await expect(control(page, 'workbench-book')).toContainText(String(row.name));
}

// 分别进入两个品牌，观察同一登录内的工作台切换。
async function independent(browser: Browser, a: BookOption, b: BookOption) {
  const page = await browser.newPage({
    locale: 'zh-CN',
    viewport: { height: 900, width: 1440 },
  });
  try {
    await pendingSelection(page);
    await select(page, a);
    // 品牌账套的人没有系统设置入口，从顶栏切换。
    await expect(control(page, 'shortcut-books')).toHaveCount(0);
    await control(page, 'book-switcher').click();
    await page.getByTestId(`switch-to-${b.id}`).click();
    await select(page, b, true);
    await capture(page, 'books-04-switched');
  } finally {
    await page.context().close();
  }
}

// 两个品牌均开通后，首次会话重新加载仍应是原总账套。
test('核准开账、第二会话待选、切换与原会话隔离', async ({ browser, page }) => {
  const source = await initial(page);
  const a = await openApproved(page, source, 1);
  const b = await openApproved(page, a.after, 2);
  expect(a.result.id).not.toBe(b.result.id);
  await independent(browser, a.result, b.result);
  const pending = listed(page);
  await page.reload();
  const restored = await pending;
  expect(restored.selectedId).toBe(source.selectedId);
  expect(restored.items).toHaveLength(3);
  await expect(control(page, 'book-current')).toBeVisible();
  await capture(page, 'books-05-original');
});
