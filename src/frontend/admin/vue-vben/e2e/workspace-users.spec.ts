// 企业用户真实办理。只连接 0007 的隔离实例，各轮使用新的合成账号。
import type { Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { pageName, rowAction } from './directory-row.tools';
import {
  branch,
  capture,
  control,
  create,
  edit,
  evidence,
  fill,
  find,
  isCall,
  paths,
  pick,
  row,
  sample,
  save,
} from './holo-directory.tools';
import { linkPerson } from './person-link.tools';

const host = 'http://127.0.0.1:5677/#';
const endpoint = 'enterprise-users/editor';
const name = `联验李四-${sample}`;
const username = `editor_${sample}`;
const secret = randomUUID();
const brands = ['云松品牌', '云溪品牌'] as const;
const jobs = [`人事主岗-${sample}`, `门店兼岗-${sample}`] as const;

test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 940, width: 1440 },
});
test.setTimeout(210_000);

// 每一名用户分别开浏览器上下文，独立登录，不共享任何会话。
async function login(page: Page, original = true) {
  const who = original ? process.env.PLAT_ADMIN : username;
  const pass = original ? process.env.PLAT_PASSWORD : secret;
  if (!who || !pass) throw new Error('缺少联验账号');
  page.setDefaultTimeout(15_000);
  await page.goto(`${host}/auth/login`);
  await page.locator('input').first().fill(who);
  const field = page.locator('input[type=password]');
  try {
    await field.fill(pass);
  } catch {
    throw new Error('登录控件异常');
  }
  const reply = page.waitForResponse((r) => isCall(r, 'POST', 'login'));
  await field.press('Enter');
  const response = await reply;
  expect(response.status()).toBe(200);
  if (original) await control(page, 'book-1').click();
  else {
    // 单一账套直接进入本人有权的组织页，再从工作台核对账套。
    await expect(page).toHaveURL(host + paths['org-units'], {
      timeout: 25_000,
    });
    await expect(branch(page, '云松品牌')).toBeVisible();
    await page.goto(`${host}/app/workbench`);
  }
  await expect(control(page, 'workbench-book')).toBeVisible({
    timeout: 25_000,
  });
}

// 明确等目标资源完成导航，不在缓存的上个表格中操作。
async function show(page: Page, kind: 'positions' | 'roles' | 'users') {
  await page.goto(host + paths[kind]);
  const labels = {
    positions: '岗位管理',
    roles: '角色管理',
    users: '用户管理',
  };
  await expect(pageName(page)).toHaveText(labels[kind]);
}

// 先创建分别归属两个品牌的岗位。
async function positions(page: Page) {
  await show(page, 'positions');
  const ids: number[] = [];
  for (const [index, title] of jobs.entries()) {
    await create(page, title, `job_${index}_${sample}`);
    await pick(page, 'orgUnitId', index === 0 ? brands[0] : brands[1]);
    await fill(page, 'headcount', '3');
    ids.push(await save(page, 'positions'));
  }
  return ids;
}

// 处理人员和角色下拉，使用实际显示的稳定标识。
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

// 开户只填资料和主兼岗，对人要另外提交，由第二位管理员核对。
async function prepare(page: Page) {
  await show(page, 'users');
  await control(page, 'create').click();
  await fill(page, 'username', username);
  await fill(page, 'realname', name);
  await fill(page, 'password', secret);
  await control(page, 'field-description')
    .locator('textarea')
    .fill('跨品牌协作，仅调整平台关系');
  for (const brand of brands) await pick(page, 'orgUnitIds', brand);
  for (const job of jobs) await pick(page, 'positionIds', job);
  await pick(page, 'primaryPositionId', jobs[0]);
  await expect(control(page, 'secondary-positions')).toContainText(jobs[1]);
  // 开户时没有选人的入口。
  await expect(control(page, 'link-later')).toBeVisible();
  await expect(page.locator('[data-identity=BIND]:visible')).toHaveCount(0);
}

// 对上人以后再编辑一次，选通用关系和两项业务范围。
async function authorize(page: Page) {
  await show(page, 'users');
  await find(page, 'users', name);
  await edit(page, name);
  await pick(page, 'roleIds', 'store_lead');
  await scope(page, 'hcm:hr');
  await scope(page, 'payroll_specialist');
}

// 只授予本人一个对象，两个角色分别回读。
async function scope(page: Page, key?: string) {
  if (key) await choose(page, 'user-scope-role', key);
  const count = await page
    .locator('[data-testid=user-scope-until]:visible')
    .count();
  if (key) await control(page, 'user-scope-add').click();
  else {
    await expect(control(page, 'user-scope-add')).toHaveCount(0);
    await expect(control(page, 'user-scope-until')).toHaveCount(1);
  }
  const end = new Date(Date.now() + 3_600_000);
  const date = new Date(end.getTime() - end.getTimezoneOffset() * 60_000)
    .toISOString()
    .slice(0, 19);
  await page
    .locator('[data-testid=user-scope-until]:visible')
    .nth(key ? count : 0)
    .fill(date);
  await page
    .locator('article:visible')
    .filter({ has: page.locator('[data-testid=user-scope-until]') })
    .last()
    .locator('[data-object=self]')
    .first()
    .click();
}

// 不将登录凭证、初始口令或请求正文写入证据。
async function submit(page: Page, key: string, reverse = false) {
  await control(page, 'user-reason').fill(`隔离联验 ${key}`);
  const preview = page.waitForResponse((r) =>
    isCall(r, 'POST', `${endpoint}/preview`),
  );
  await control(page, reverse ? 'member-preview' : 'save').click();
  const reviewed = await preview;
  expect(reviewed.status()).toBe(200);
  await expect(control(page, 'user-confirm')).toBeVisible();
  await capture(page, `editor-${key}`);
  const apply = page.waitForResponse((r) =>
    isCall(r, 'POST', `${endpoint}/apply`),
  );
  await control(page, 'user-confirm').click();
  const accepted = await apply;
  expect(accepted.status()).toBe(200);
  await expect(control(page, 'user-confirm')).toBeHidden();
  const receipt = (await accepted.json()) as { id: number };
  return receipt.id;
}

// 在角色成员页独立撤回、重新分配，校验真实回读。
async function reverse(page: Page, id: number, remove: boolean) {
  await show(page, 'roles');
  await rowAction(row(page, 'HR 专员'), 'members');
  await control(page, `member-business-${id}`).click();
  await (remove ? control(page, 'scope-revoke').click() : scope(page));
  expect(await submit(page, remove ? 'role-revoke' : 'role-assign', true)).toBe(
    id,
  );
  if (await control(page, 'member-close').isVisible())
    await control(page, 'member-close').click();
}

// 普通岗位变化直接保存，不修改身份及原有期限。
async function verify(page: Page, id: number, ids: number[]) {
  await show(page, 'users');
  const item = await find(page, 'users', name);
  expect(item.id).toBe(id);
  expect(item.positionIds).toEqual(expect.arrayContaining(ids));
  expect(item.orgUnitIds).toHaveLength(2);
  expect(item.roleIds).toHaveLength(3);
  await edit(page, name);
  await expect(control(page, 'user-business')).toContainText('review-002');
  await expect(control(page, 'field-primaryPositionId')).toContainText(jobs[0]);
  await pick(page, 'primaryPositionId', jobs[1]);
  await save(page, 'users', id);
  await edit(page, name);
  await expect(control(page, 'field-primaryPositionId')).toContainText(jobs[1]);
  await expect(control(page, 'secondary-positions')).toContainText(jobs[0]);
  await capture(page, 'editor-position');
  await control(page, 'cancel').click();
}

// 用户获得当前账套管理资格，原管理员继续有权，验证后由原管理人撤回。
async function manage(page: Page, id: number, grant: boolean) {
  await show(page, 'users');
  await edit(page, name);
  const action = grant ? 'ADD' : 'REMOVE';
  await page.locator(`[data-admin=${action}]`).first().click();
  expect(await submit(page, `admin-${action}`)).toBe(id);
}

// 仅操作本轮创建的用户。
test('用户资料、主兼岗、本人范围、角色页反向办理和管理员增撤', async ({
  browser,
  page,
}) => {
  await login(page);
  const ids = await positions(page);
  if (!ids[0] || !ids[1]) throw new Error('未读到两个独立的岗位编号');
  await prepare(page);
  const id = await save(page, 'users');
  await linkPerson(browser, page, { person: 'review-002', realname: name });
  await authorize(page);
  expect(await submit(page, 'authorize')).toBe(id);
  await evidence({ primary: ids[1], secondary: ids[0], userId: id });
  await verify(page, id, ids);
  await reverse(page, id, true);
  await reverse(page, id, false);
  await manage(page, id, true);
  const other = await browser.newPage({ locale: 'zh-CN' });
  try {
    await login(other, false);
    await expect(control(other, 'workbench-book')).toContainText('集团总账套');
    await expect(other.getByText('查看排班').first()).toBeVisible();
    await capture(other, 'editor-independent');
  } finally {
    await other.close();
  }
  await manage(page, id, false);
  await expect(row(page, name)).toContainText('薪酬专员');
  await capture(page, 'editor-final');
});
