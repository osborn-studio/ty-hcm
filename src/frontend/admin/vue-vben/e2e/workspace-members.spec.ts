// 0004 隔离工作台内，用两个实际标签页核对同一用户关系、版本冲突和双向回读。
import type { Page } from '@playwright/test';

import type { Item } from './holo-directory.tools';

import process from 'node:process';

import { expect, test } from '@playwright/test';

// 使用原 0003 辅助组件，登录与导航限定在本次独立实例。
import { pageName, rowAction } from './directory-row.tools';
import {
  account,
  capture,
  control,
  create,
  credential,
  edit,
  evidence,
  fill,
  find,
  // 公用表单及接口定位
  input,
  isCall,
  paths,
  pick,
  row,
  sample,
  save,
} from './holo-directory.tools';

// 在 Chrome 中使用桌面尺寸测试。
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 900, width: 1440 },
});
test.setTimeout(180_000);

// 每轮使用不同的合成身份，测试输出只包含样本号和稳定编号。
const origin = 'http://127.0.0.1:5674/#';
const primary = `成员联验甲${sample}`;
const other = `成员联验乙${sample}`;
const label = `成员联验${sample}`;
interface Sample {
  member: number; // 合成用户
  other: number; // 由用户页并发添加并始终保留的角色
  primary: number; // 角色页撤回和重新分配的角色
}

// 只在整合版登录页输入注入的测试管理员，凭据不得出现在报错里。
async function login(page: Page) {
  page.setDefaultTimeout(15_000);
  const { PLAT_ADMIN: admin, PLAT_PASSWORD: password } = process.env;
  if (!admin || !password) throw new Error('缺少整合工作台联验凭据');
  await page.goto(`${origin}/auth/login`);
  await page.locator('input').first().fill(admin);
  const secret = page.locator('input[type=password]');
  try {
    await secret.fill(password);
  } catch {
    throw new Error('登录页未能填写测试凭据');
  }
  const pending = page.waitForResponse((r) => isCall(r, 'POST', 'login'));
  await secret.press('Enter');
  // 确认响应与实际页面跳转。
  const result = await pending;
  expect(result.status()).toBe(200);
  await expect(page).not.toHaveURL(/auth\/login/u, { timeout: 30_000 });
}

// 不能复用 0003 的登录和跳转常量，避免操作仍在验收的旧版本。
async function visit(page: Page, kind: 'roles' | 'users') {
  const pending = page.waitForResponse(
    (r) =>
      isCall(r, 'GET', kind) && new URL(r.url()).searchParams.has('pageSize'),
  );
  await page.goto(origin + paths[kind]);
  const result = await pending;
  expect(result.status()).toBe(200);
  await expect(pageName(page)).toHaveText(
    kind === 'roles' ? '角色管理' : '用户管理',
  );
}

// 在工作台新建两个独立的普通角色。
async function addRole(page: Page, name: string, kind: string) {
  await create(page, name, `scope_${kind}_${sample}`);
  await control(page, `permission-directory:${kind}:read`).click();
  return save(page, 'roles');
}

// 用户页首次选择甲角色，乙角色留作并发的最新分配。
async function setup(page: Page) {
  await login(page);
  await visit(page, 'roles');
  const a = await addRole(page, primary, 'org');
  const b = await addRole(page, other, 'position');
  await visit(page, 'users');
  await control(page, 'create').click();
  await fill(page, 'username', account);
  await fill(page, 'realname', label);
  await fill(page, 'password', credential);
  // 第一个角色由用户页直接分配。
  await pick(page, 'roleIds', primary);
  const member = await save(page, 'users');
  const result = await find(page, 'users', label);
  expect(result.roleIds).toEqual([a]);
  return { member, other: b, primary: a };
}

// 使用当前浏览器中的另一个管理标签页打开角色，核对初始回读。
async function inspect(page: Page, ids: Sample) {
  page.setDefaultTimeout(15_000);
  await visit(page, 'roles');
  const role = await find(page, 'roles', primary);
  expect(role.memberIds).toContain(ids.member);
  await rowAction(row(page, primary), 'members');
  await expect(control(page, 'role-members')).toBeVisible();
  const directory = control(page, 'member-directory');
  if (await directory.isVisible()) await directory.click();
  await input(page, 'member-search').fill(label);
  await expect(checkbox(page, ids.member)).toBeChecked();
  await capture(page, 'workspace-01-members');
}

// Ant 复选框可能把 data-testid 放在标签或输入框上。
function checkbox(page: Page, id: number) {
  return page
    .getByRole('checkbox', { name: new RegExp(label, 'u') })
    .and(
      page.locator(
        `input[data-testid="member-${id}"],[data-testid="member-${id}"] input`,
      ),
    );
}

// 在用户页增加乙角色，角色页此时仍持有旧版本。
async function concurrent(page: Page, ids: Sample) {
  await edit(page, label);
  await pick(page, 'roleIds', other);
  await save(page, 'users', ids.member);
  const current = await find(page, 'users', label);
  expect(new Set(current.roleIds)).toEqual(new Set([ids.other, ids.primary]));
  return current.version;
}

// 操作抽屉一次只确认一名用户，观察真实接口与单字段掩码。
async function commit(page: Page, id: number, status: number) {
  await checkbox(page, id).locator('xpath=ancestor::label').click();
  await expect(control(page, 'member-review')).toContainText(label);
  const response = page.waitForResponse((r) => isCall(r, 'PUT', `users/${id}`));
  await control(page, 'member-save').click();
  const reply = await response;
  expect(reply.status()).toBe(status);
  // 仅比较关系，不输出请求正文。
  const payload = reply.request().postDataJSON() as {
    data: Item;
    expectedVersion: string;
    updateMask: string[];
  };
  expect(payload.updateMask).toEqual(['roleIds']);
  expect(Object.keys(payload.data)).toEqual(['roleIds']);
  return payload;
}

// 拒绝旧版本后，必须重新加载才允许继续，不可自动重发。
async function stale(page: Page, ids: Sample, version: string | undefined) {
  const rejected = await commit(page, ids.member, 409);
  expect(rejected.expectedVersion).not.toBe(version);
  await expect(control(page, 'member-error')).toBeVisible();
  await expect(control(page, 'member-save')).toBeDisabled();
  await capture(page, 'workspace-02-conflict');
  await control(page, 'member-refresh').click();
  await expect(control(page, 'member-error')).toHaveCount(0);
  await expect(checkbox(page, ids.member)).toBeChecked();
}

// 成功提交后必须等到授权用户和角色的重新读取，才能确认变更已经生效。
async function toggle(page: Page, ids: Sample, assign: boolean) {
  const saved = await commit(page, ids.member, 200);
  const expected = assign ? [ids.other, ids.primary] : [ids.other];
  expect(new Set(saved.data.roleIds)).toEqual(new Set(expected));
  await expect(control(page, 'member-review')).toHaveCount(0);
  await expect(control(page, 'member-total')).toContainText(
    assign ? '1 人' : '0 人',
  );
  // 回读稳定后再保留当前操作结果。
  await expect(checkbox(page, ids.member)).toBeChecked({ checked: assign });
  await capture(
    page,
    assign ? 'workspace-04-restored' : 'workspace-03-revoked',
  );
  return saved.expectedVersion;
}

// 用户页同时核对列表响应和重新打开的表单，始终保留后加入的乙角色。
async function verifyUser(page: Page, ids: Sample, assigned: boolean) {
  const current = await find(page, 'users', label);
  const expected = assigned ? [ids.primary, ids.other] : [ids.other];
  expect(new Set(current.roleIds)).toEqual(new Set(expected));
  await edit(page, label);
  const roles = control(page, 'field-roleIds');
  await expect(roles).toContainText(other);
  await (assigned
    ? expect(roles).toContainText(primary)
    : expect(roles).not.toContainText(primary));
  await control(page, 'cancel').click();
  await expect(control(page, 'save')).toHaveCount(0);
  return current.version;
}

// 用户页与角色页使用同一会话和同一版本号，禁止另开写入链。
test('角色成员双向操作保留并发的新关系，旧版本拒绝后可重读', async ({
  context,
  page,
}) => {
  const ids = await setup(page);
  await evidence({ ...ids });
  const roles = await context.newPage();
  await inspect(roles, ids);
  const latest = await concurrent(page, ids);
  await stale(roles, ids, latest);
  // 拒绝旧请求后，客户端必须先读取最新版本。
  expect(await verifyUser(page, ids, true)).toBe(latest);
  expect(await toggle(roles, ids, false)).toBe(latest);
  const after = await verifyUser(page, ids, false);
  expect(await toggle(roles, ids, true)).toBe(after);
  await verifyUser(page, ids, true);
  await control(roles, 'member-close').click();
  await expect(control(roles, 'role-members')).toHaveCount(0);
});
