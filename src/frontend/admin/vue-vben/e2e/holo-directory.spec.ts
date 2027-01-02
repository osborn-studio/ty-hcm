// 0003 通用目录的组织、岗位、角色和用户联验。每次用独立样本，保留对象编号供隔离库回读。
import type { Browser, Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { headline } from './directory-row.tools';
import {
  account,
  capture,
  control,
  create,
  credential,
  edit,
  evidence,
  fill,
  filter,
  find,
  input,
  isCall,
  listed,
  login,
  open,
  panel,
  pick,
  row,
  sample,
  save,
} from './holo-directory.tools';
import { entry } from './shell.tools';

test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 900, width: 1440 },
});
test.setTimeout(300_000);

// 组织、部门和岗位均带随机批次标志，测试不编辑用户原有对象。
const company = `联验公司${sample}`;
const office = `联验部门${sample}`;
const dispatch = `调度岗${sample}`;
const service = `接待岗${sample}`;
const observer = `组织查阅${sample}`;
const operator = `岗位查阅${sample}`;
const employee = `验收成员${sample}`;
const manager = `目录负责人${sample}`;

// 清点所有测试对象及其服务端分配的主键。
interface Objects {
  company: number; // 公司
  dispatch: number; // 公司岗位
  member: number; // 合成账号
  observer: number; // 组织权限角色
  office: number; // 部门
  operator: number; // 岗位权限角色
  service: number; // 部门岗位
}

// 填过内容再取消会先问一句，点放弃才关。
async function abandon(page: Page) {
  await control(page, 'cancel').click();
  await control(page, 'drawer-discard-confirm').click();
  await expect(control(page, 'save')).toBeHidden();
}

// 取消后重新加载并确认服务器未新增记录。
async function cancellation(page: Page) {
  const name = `撤销新建${sample}`;
  await create(page, name, `cancel${sample}`);
  await abandon(page);
  await page.reload();
  const data = await filter(page, 'org-units', name);
  expect(Number(data.total ?? 0)).toBe(0);
  await expect(row(page, name)).toHaveCount(0);
  await expect(control(page, 'empty')).toBeVisible();
  await filter(page, 'org-units', '');
}

// 第一次新增双击保存，确保只得到一个业务对象。
async function organization(page: Page) {
  await cancellation(page);
  await create(page, company, `co${sample}`);
  const root = await save(page, 'org-units', undefined, true);
  const byName = await filter(page, 'org-units', company);
  expect(byName.items?.map((item) => item.id)).toEqual([root]);
  await create(page, office, `dep${sample}`);
  await pick(page, 'parentId', company);
  await pick(page, 'type', '部门');
  const department = await save(page, 'org-units');
  const child = await find(page, 'org-units', office);
  expect(child.parentId).toBe(root);
  expect(child.type).toBe('DEPARTMENT');
  return { company: root, office: department };
}

// 在对应机构新建岗位，随后复核编制人数及状态。
async function position(
  page: Page,
  name: string,
  parent: string,
  code: string,
) {
  await create(page, name, code);
  await pick(page, 'orgUnitId', parent);
  await fill(page, 'headcount', '3');
  const id = await save(page, 'positions');
  const saved = await find(page, 'positions', name);
  expect(saved.id).toBe(id);
  expect(saved.headcount).toBe(3);
  return id;
}

// 仅修改已有样本的状态和人数，确保保存后可再次使用。
async function switchPosition(page: Page, id: number, enabled: boolean) {
  await edit(page, service);
  await fill(page, 'headcount', '7');
  await pick(page, 'status', enabled ? '启用' : '停用');
  await save(page, 'positions', id);
  const selected = await find(page, 'positions', service);
  expect(selected.status).toBe(enabled ? 'ON' : 'OFF');
  expect(selected.headcount).toBe(7);
}

// 分支切换核对界面、分页总数与响应一致，不能混合前一分支的人员或岗位。
async function branch(
  page: Page,
  resource: 'positions' | 'users',
  id: number,
  expected: number,
) {
  const next = page.waitForResponse(
    (r) =>
      isCall(r, 'GET', resource) &&
      new URL(r.url()).searchParams.get('orgUnitId') === String(id),
  );
  await control(page, `branch-${id}`).click();
  const result = await next;
  expect(result.status()).toBe(200);
  const data = await result.json();
  expect(data.total).toBe(String(expected));
  await expect(headline(page)).toContainText(String(expected));
}

// 父节点包含直属岗位和部门岗位，子节点只含后者。
async function positions(
  page: Page,
  tree: { company: number; office: number },
) {
  await open(page, 'positions');
  const first = await position(page, dispatch, company, `dispatch${sample}`);
  const second = await position(page, service, office, `service${sample}`);
  await switchPosition(page, second, false);
  await switchPosition(page, second, true);
  await filter(page, 'positions', '');
  await branch(page, 'positions', tree.company, 2);
  await expect(row(page, dispatch)).toBeVisible();
  await branch(page, 'positions', tree.office, 1);
  await expect(row(page, service)).toBeVisible();
  await expect(row(page, dispatch)).toHaveCount(0);
  await capture(page, '02-positions');
  return { dispatch: first, service: second };
}

// 创建一项可选角色，先授予具体资源的读取权。
async function role(page: Page, name: string, type: string) {
  await create(page, name, `${type}_${sample}`);
  await control(page, `permission-directory:${type}:read`).click();
  const id = await save(page, 'roles');
  const saved = await find(page, 'roles', name);
  expect(saved.id).toBe(id);
  expect(saved.permissionIds).toHaveLength(1);
  return id;
}

// 真实分页摆脱四角色上限，同时验证变更权限前后的角色树。
async function roles(page: Page) {
  await open(page, 'roles');
  const a = await role(page, observer, 'org');
  const b = await role(page, operator, 'position');
  const current = await filter(page, 'roles', '');
  // 仅当样本不足五个时再增设空白角色。
  for (let i = Number(current.total); i < 5; i++) {
    await create(page, `轮岗${sample}-${i}`, `extra_${sample}_${i}`);
    await save(page, 'roles');
  }
  const listing = await filter(page, 'roles', '');
  expect(Number(listing.total)).toBeGreaterThan(4);
  await expect(headline(page)).toContainText(String(listing.total));
  await capture(page, '03-roles');
  return { observer: a, operator: b };
}

// 在同一用户编辑页多选组织、岗位和角色。
async function newMember(page: Page) {
  await open(page, 'users');
  await control(page, 'create').click();
  await fill(page, 'username', account);
  await fill(page, 'realname', employee);
  await fill(page, 'password', credential);
  for (const name of [company, office]) await pick(page, 'orgUnitIds', name);
  for (const name of [dispatch, service]) await pick(page, 'positionIds', name);
  for (const name of [observer, operator]) await pick(page, 'roleIds', name);
  return save(page, 'users');
}

// 逐一核对持久化多值集合，不依赖服务端返回次序。
async function memberDetail(page: Page, all: Objects, label: string) {
  const person = await find(page, 'users', label);
  expect(person.id).toBe(all.member);
  expect(new Set(person.orgUnitIds)).toEqual(
    new Set([all.company, all.office]),
  );
  expect(new Set(person.positionIds)).toEqual(
    new Set([all.dispatch, all.service]),
  );
  expect(new Set(person.roleIds)).toEqual(
    new Set([all.observer, all.operator]),
  );
  await edit(page, label);
  await expect(input(page, 'field-realname')).toHaveValue(label);
  await expect(control(page, 'field-orgUnitIds')).toContainText(company);
  await expect(control(page, 'field-orgUnitIds')).toContainText(office);
  await expect(control(page, 'field-positionIds')).toContainText(dispatch);
  await expect(control(page, 'field-roleIds')).toContainText(observer);
}

// 仅更改姓名，再次打开后组织、岗位、角色不能被其他字段的更新覆盖。
async function changeMember(page: Page, all: Objects) {
  await memberDetail(page, all, employee);
  await fill(page, 'realname', manager);
  await save(page, 'users', all.member);
  await page.reload();
  await memberDetail(page, all, manager);
  await capture(page, '04-user-relations');
  await control(page, 'cancel').click();
  await filter(page, 'users', '');
  await branch(page, 'users', all.company, 1);
  await branch(page, 'users', all.office, 1);
  await expect(row(page, manager)).toBeVisible();
}

// 负责人从刚创建的可见用户中选择。重新查询确认排序和负责人编号。
async function leader(page: Page, all: Objects) {
  await open(page, 'org-units');
  await find(page, 'org-units', office);
  await edit(page, office);
  await expect(control(page, 'field-parentId')).toContainText(company);
  await pick(page, 'leaderId', manager);
  await fill(page, 'sortOrder', '17');
  await save(page, 'org-units', all.office);
  await page.reload();
  const updated = await find(page, 'org-units', office);
  expect(updated.leaderId).toBe(all.member);
  expect(updated.sortOrder).toBe(17);
  expect(updated.parentId).toBe(all.company);
  await edit(page, office);
  await expect(control(page, 'field-parentId')).toContainText(company);
  await capture(page, '01-organization-parent');
  await fill(page, 'sortOrder', '18');
  await abandon(page);
  await page.reload();
  const unchanged = await find(page, 'org-units', office);
  expect(unchanged.version).toBe(updated.version);
  expect(unchanged.sortOrder).toBe(17);
  await capture(page, '01-organization');
}

// 在成员视角比较只读与可维护两种实际授权。
async function observe(page: Page) {
  const member = await find(page, 'org-units', office);
  expect(member.name).toBe(office);
  await expect(control(page, 'create')).toHaveCount(0);
  await expect(row(page, office).getByTestId('edit')).toHaveCount(0);
  await expect(page.getByText('角色管理', { exact: true })).toHaveCount(0);
  await expect(page.getByText('用户管理', { exact: true })).toHaveCount(0);
  await expect(entry(page, 'role')).toHaveCount(0);
  await expect(entry(page, 'user')).toHaveCount(0);
  await capture(page, '05-read-only');
}

// 管理员编辑角色权限树，成员重新打开后应可以看到维护动作。
async function grant(page: Page, all: Objects) {
  await open(page, 'roles');
  const previous = await find(page, 'roles', observer);
  expect(previous.memberIds).toContain(all.member);
  await edit(page, observer);
  await control(page, 'permission-directory:org:write').click();
  await capture(page, '06-permission-tree');
  await save(page, 'roles', all.observer);
  const updated = await find(page, 'roles', observer);
  expect(updated.permissionIds).toHaveLength(2);
}

// 从用户页撤销全部角色，组织和岗位仍保留。
async function revoke(page: Page, all: Objects) {
  await open(page, 'users');
  await find(page, 'users', manager);
  await edit(page, manager);
  for (const name of [observer, operator]) await pick(page, 'roleIds', name);
  await save(page, 'users', all.member);
  const saved = await find(page, 'users', manager);
  expect(saved.roleIds ?? []).toHaveLength(0);
  expect(saved.orgUnitIds).toHaveLength(2);
  expect(saved.positionIds).toHaveLength(2);
  await open(page, 'roles');
  const after = await find(page, 'roles', observer);
  expect(after.memberIds ?? []).not.toContain(all.member);
}

// 从仍开着的旧页签发起查询，真实接口拒绝，未授权数据消失。
async function rejected(page: Page) {
  const response = listed(page, 'org-units');
  await control(page, 'refresh').click();
  const denied = await response;
  expect(denied.status()).toBe(403);
  await expect(row(page, office)).toHaveCount(0);
  await expect(control(page, 'create')).toHaveCount(0);
  await page.reload();
  await expect(panel(page)).toHaveCount(0);
  await expect(page.getByText(office, { exact: true })).toHaveCount(0);
}

// 独立会话确认当前权限已彻底收回。旧地址在刷新后也不得泄露计数。
async function verifyWelcome(page: Page) {
  await expect(control(page, 'no-access')).toBeVisible();
  await expect(page.getByText('组织管理', { exact: true })).toHaveCount(0);
  await expect(entry(page, 'org')).toHaveCount(0);
  await expect(headline(page).filter({ hasText: /\d/u })).toHaveCount(0);
  await capture(page, '07-after-revocation');
}

// 使用独立的真实浏览器上下文隔离管理员和普通角色的会话。
async function memberSession(browser: Browser, admin: Page, all: Objects) {
  const member = await browser.newPage({
    locale: 'zh-CN',
    viewport: { height: 900, width: 1440 },
  });
  try {
    await login(member, true);
    await observe(member);
    await grant(admin, all);
    await member.reload();
    await find(member, 'org-units', office);
    await expect(control(member, 'create')).toBeVisible();
    await expect(row(member, office).getByTestId('edit')).toBeVisible();
    await revoke(admin, all);
    await rejected(member);
  } finally {
    await member.context().close();
  }
  const fresh = await browser.newPage({
    locale: 'zh-CN',
    viewport: { height: 900, width: 1440 },
  });
  try {
    await login(fresh, true, true);
    await verifyWelcome(fresh);
  } finally {
    await fresh.context().close();
  }
}

// 按通用功能顺序办理，不进入任何 HR 专项流程。
test('组织、岗位、多值关系、菜单动作、撤权和重新登录', async ({
  browser,
  page,
}) => {
  await login(page);
  await expect(page.getByText(/租户管理|听力筛查|订阅套餐/)).toHaveCount(0);
  const tree = await organization(page);
  const jobs = await positions(page, tree);
  const scope = await roles(page);
  const member = await newMember(page);
  const all = { ...tree, ...jobs, ...scope, member };
  await evidence(all);
  await changeMember(page, all);
  await leader(page, all);
  await memberSession(browser, page, all);
});
