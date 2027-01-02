// 目录验收只走用户界面。HTTP 观察只记录资源、状态和回执中的非敏感编号。
import type { Locator, Page, Response } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import { mkdir, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { expect } from '@playwright/test';

import { pageName, rowAction } from './directory-row.tools';

// 通用目录四类资源与前端实际路径。
export const paths = {
  'org-units': '/app/opm/org_unit',
  positions: '/app/opm/position',
  roles: '/app/permission/role',
  users: '/app/opm/user/list',
};
export type Resource = keyof typeof paths;
const titles = {
  'org-units': '组织管理',
  positions: '岗位管理',
  roles: '角色管理',
  users: '用户管理',
};

// 仅在项目隔离实例运行，不接受任意远端地址。
const origin = 'http://127.0.0.1:5673/#';
export const sample = randomUUID().slice(0, 8);
// 每次验收独立生成用户名和用完即弃的账号凭据。
export const account = `org_${sample}`;
export const credential = randomUUID();

// 只读取画面断言需要的公开字段。
export interface Item {
  headcount?: number; // 岗位编制
  id: number; // 稳定标识
  leaderId?: number; // 组织负责人
  memberIds?: number[]; // 已分配成员
  name?: string; // 组织、岗位或角色名称
  orgUnitId?: number; // 所属组织
  orgUnitIds?: number[]; // 组织分配
  parentId?: number; // 直属上级
  permissionIds?: number[]; // 菜单及动作
  positionIds?: number[]; // 岗位分配
  realname?: string; // 合成账号姓名
  roleIds?: number[]; // 角色分配
  sortOrder?: number; // 组织排序
  status?: string; // 有效状态
  type?: string; // 节点类型
  version?: string; // 对象版本
}

// 列表回读保留原始总数，避免把 64 位统计经过 JS 数字转换。
export interface Result {
  items?: Item[]; // 获权的当前页
  total?: string; // 过滤后总量
}

// 通过显式的证据目录保存浏览器截屏，屏蔽所有凭据输入。
export async function capture(page: Page, step: string) {
  const folder = process.env.HOLO_EVIDENCE;
  if (!folder) return;
  await mkdir(folder, { recursive: true });
  await page.screenshot({
    animations: 'disabled',
    fullPage: true,
    mask: [page.locator('input[type=password]')],
    path: join(folder, `${step}-${sample}.png`),
  });
}

// 保存合成数据标识，交给独立数据库回读核对。永不落请求正文或凭据。
export async function evidence(values: Record<string, number>) {
  const folder = process.env.HOLO_EVIDENCE;
  if (!folder) return;
  await mkdir(folder, { recursive: true });
  const content = JSON.stringify({ sample, ...values }, null, 2);
  await writeFile(join(folder, `objects-${sample}.json`), content);
}

// 识别指定接口。忽略列表请求发起时的反向代理前缀。
export function isCall(response: Response, method: string, path: string) {
  return (
    response.request().method() === method &&
    new URL(response.url()).pathname.endsWith(`/admin/v1/${path}`)
  );
}

// 只从登录表单获取会话，完全使用项目的凭据加密、菜单和权限加载。
export async function login(page: Page, member = false, welcome = false) {
  page.setDefaultTimeout(20_000);
  const username = member ? account : process.env.PLAT_ADMIN;
  const password = member ? credential : process.env.PLAT_PASSWORD;
  if (!username || !password) throw new Error('缺少隔离实例测试账号');
  await page.goto(`${origin}/auth/login`);
  await page.locator('input').first().fill(username);
  const secret = page.locator('input[type=password]');
  // 密码输入失败时保留操作阶段，不输出 Playwright 的 fill 参数。
  try {
    await secret.fill(password);
  } catch {
    throw new Error('登录页密码控件不可用');
  }
  const result = page.waitForResponse((r) => isCall(r, 'POST', 'login'));
  await secret.press('Enter');
  const loginReply = await result;
  expect(loginReply.status()).toBe(200);
  if (welcome) {
    await expect(page).toHaveURL(`${origin}/app/welcome`, { timeout: 30_000 });
    return;
  }
  await expect(page).toHaveURL(`${origin}${paths['org-units']}`, {
    timeout: 30_000,
  });
  await expect(panel(page)).toBeVisible();
}

// 保持与实际导航生成的浏览器地址一致，刷新后也要能从收藏地址正常进入。
export async function open(page: Page, resource: Resource) {
  const target = `${origin}${paths[resource]}`;
  if (page.url() === target) return;
  // 用户编辑页也会加载角色和岗位候选。等目标页带分页的列表并核对标题。
  const response = page.waitForResponse(
    (r) =>
      isCall(r, 'GET', resource) &&
      new URL(r.url()).searchParams.has('pageSize'),
  );
  await page.goto(target);
  const reply = await response;
  expect(reply.status()).toBe(200);
  await expect(panel(page)).toBeVisible();
  await expect(pageName(page)).toHaveText(titles[resource]);
}

// 只定位激活页，避免其他缓存页的表格干扰。
export function panel(page: Page) {
  return page.locator('[data-testid="directory-page"]:visible');
}

// 将按钮和字段定位限定到当前可见区域。
export function control(page: Page, id: string) {
  return page.locator(`[data-testid="${id}"]:visible`).first();
}

// 表单项可能由输入框本身或表单装饰容器提供标识。
export function input(page: Page, id: string) {
  const key = `[data-testid="${id}"]:visible`;
  return page.locator(`input${key}, ${key} input:visible`).first();
}

// 组织页左边是树，按名称找节点。
export function branch(page: Page, name: string) {
  return page.getByRole('treeitem', { exact: true, name });
}

// 点开树上的组织，核对详情里写的上级。
export async function under(page: Page, name: string, parent: string) {
  await branch(page, name).click();
  await expect(control(page, 'org-path')).toContainText(parent);
}

// 名称和编码均为随机合成样本，按表格行定位。
export function row(page: Page, label: string) {
  return panel(page)
    .locator('tbody tr:visible')
    .filter({ hasText: label })
    .first();
}

// 根据查询与关键词匹配真实请求的回读，避免误把整套候选当作页面列表。
export function listed(page: Page, resource: Resource, keyword?: string) {
  return page.waitForResponse((r) => {
    if (!isCall(r, 'GET', resource)) return false;
    const query = new URL(r.url()).searchParams;
    return keyword === undefined || (query.get('keyword') ?? '') === keyword;
  });
}

// 通过页面搜索按钮触发当前筛选并校验接口结果。
export async function filter(page: Page, resource: Resource, keyword: string) {
  const next = listed(page, resource, keyword);
  await input(page, 'keyword').fill(keyword);
  await control(page, 'search').click();
  const response = await next;
  expect(response.status()).toBe(200);
  return (await response.json()) as Result;
}

// 非空场景必须同时满足服务端列表和页面表格的回读条件。
export async function find(page: Page, resource: Resource, label: string) {
  const result = await filter(page, resource, label);
  await expect(row(page, label)).toBeVisible();
  const item = result.items?.find(
    (i) => i.name === label || i.realname === label,
  );
  if (!item?.id) throw new Error(`列表回读未命中 ${label}`);
  return item;
}

// 在真实的 Ant 下拉中选值，支持树选择和多值选择。
function matchingOption(menu: Locator, label: string) {
  const option = menu.locator(
    '.ant-select-item-option-content, .ant-select-tree-title',
  );
  return option.filter({ hasText: label }).first();
}

// 主动输入筛选能覆盖早于当前分页创建的组织和用户候选。
export async function pick(page: Page, field: string, label: string) {
  const select = control(page, `field-${field}`);
  const combo = select.locator('input[role=combobox]');
  // 已选标签会换行，直接点容器中心可能命中某个标签的删除按钮。
  const trigger = (await select.locator('.ant-select-multiple').count())
    ? combo
    : select;
  await trigger.click();
  const menu = page.locator('.ant-select-dropdown:visible').last();
  await expect(menu).toBeVisible();
  if ((await combo.count()) && (await combo.isEditable())) {
    await combo.fill(label);
  }
  const option = matchingOption(menu, label);
  await option.click();
  // 单选自己会收起。多选按 Esc 只收菜单，不关抽屉，Tab 按规定留在菜单里。
  if ((await combo.getAttribute('aria-expanded')) === 'true') {
    await combo.press('Escape');
  }
  await expect(menu).toBeHidden();
}

// 表单字段使用固定协议名，避免同名输入混入筛选栏。
export async function fill(page: Page, field: string, value: string) {
  try {
    await input(page, `field-${field}`).fill(value);
  } catch (error) {
    if (field === 'password') throw new Error('初始密码输入控件不可用');
    throw error;
  }
}

// 创建通用资源，明确填写名称和稳定编码。
export async function create(page: Page, name: string, code: string) {
  await control(page, 'create').click();
  await fill(page, 'name', name);
  await fill(page, 'code', code);
}

// 对目标行执行编辑。
export async function edit(page: Page, label: string) {
  await rowAction(row(page, label), 'edit');
  await expect(control(page, 'save')).toBeVisible();
}

// 等待真实写入及回读，禁止从成功提示推断数据库效果。
export async function save(
  page: Page,
  resource: Resource,
  id?: number,
  double = false,
) {
  const route = id ? `${resource}/${id}` : resource;
  const method = id ? 'PUT' : 'POST';
  const response = page.waitForResponse((r) => isCall(r, method, route));
  const button = control(page, 'save');
  await (double ? button.dblclick() : button.click());
  const result = await response;
  expect(result.status()).toBe(200);
  const receipt = (await result.json()) as Item;
  expect(receipt.id).toBeGreaterThan(0);
  if (id) expect(receipt.id).toBe(id);
  expect(receipt.version).toMatch(/^\d+$/);
  await expect(control(page, 'save')).toBeHidden();
  return receipt.id;
}
