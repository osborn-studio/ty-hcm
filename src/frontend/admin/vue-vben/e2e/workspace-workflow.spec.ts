// 双会话从真实开户开始，禁止将初始凭据写入快照和证据。
import type { Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { pageName, rowAction } from './directory-row.tools';
import {
  branch,
  capture,
  control,
  evidence,
  fill,
  find,
  isCall,
  paths,
  row,
  sample,
  under,
} from './holo-directory.tools';

const host = 'http://127.0.0.1:5680/#';
const endpoint = 'enterprise-users/editor';
const prefix = 'enterprise-access/';
const flow = 'enterprise-workflow/';
const people = [
  {
    name: `组织发起人-${sample}`,
    person: process.env.WORK_OWNER,
    secret: randomUUID(),
    username: `maker_${sample}`,
  },
  {
    name: `组织复核人-${sample}`,
    person: process.env.WORK_REVIEWER,
    secret: randomUUID(),
    username: `checker_${sample}`,
  },
] as const;
type Person = (typeof people)[number];
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 990, width: 1440 },
});
test.setTimeout(210_000);

// 从真实登录选账进入，普通员工只由个人授权取得一个账套。
async function sign(page: Page, who?: Person) {
  const user = who?.username ?? process.env.PLAT_ADMIN;
  const pass = who?.secret ?? process.env.PLAT_PASSWORD;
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
  if (!who) await control(page, 'book-1').click();
  await expect(control(page, 'workbench-book')).toBeVisible({
    timeout: 25_000,
  });
}

async function choose(page: Page, field: string, text: string) {
  const box = control(page, field);
  await box.click();
  const menu = page.locator('.ant-select-dropdown:visible').last();
  const options = menu.locator('.ant-select-item-option-content');
  await expect(options.first()).toBeVisible();
  if (
    ['direct-item', 'user-person'].includes(field) &&
    (await options.filter({ hasText: text }).count()) === 0
  ) {
    await menu.hover();
    await page.mouse.wheel(0, 420);
  }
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
async function register(page: Page, who: Person) {
  const { name, person, secret, username } = who;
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
  await choose(page, 'direct-object', '天沐餐饮集团');
  const today = new Date();
  const next = new Date(today.getTime() + 3_600_000);
  const local = (d: Date) =>
    new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString();
  await control(page, 'direct-until').fill(local(next).slice(0, 16));
  await control(page, 'direct-date-from').fill(local(today).slice(0, 10));
  await control(page, 'direct-date-to').fill(local(next).slice(0, 10));
  await change(page, `审批隔离验收 · ${item}`);
  await expect(control(page, 'access-current')).toContainText(item);
}

// 分别建立两个普通成员并按当前根组织授权。
async function account(page: Page, who: Person, items: string[]) {
  await sign(page);
  const id = await register(page, who);
  for (const label of items) await grant(page, label);
  return id;
}
function stamp(offset: number) {
  const d = new Date(Date.now() + offset * 60_000);
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString();
}

// 选择实名核准的第二位成员，不能将审批权交给管理员本人。
async function publish(page: Page) {
  await sign(page);
  await control(page, 'work-rules').click();
  await control(page, 'rule-scope').selectOption('0');
  await control(page, 'rule-start').fill(stamp(-1).slice(0, 16));
  await control(page, 'rule-end').fill(stamp(120).slice(0, 16));
  await control(page, 'rule-person-0').selectOption(people[1].person ?? '');
  await control(page, 'rule-reason').fill('隔离验证下级组织');
  const r = await post(page, 'rule-publish', `${flow}save-rule`);
  await expect(control(page, 'work-rule')).toContainText(people[1].name);
  await capture(page, 'published');
  const rule = await r.json();
  return Number(rule.id);
}

// 每一步都从真实登录后的受理回执回读。
async function act(page: Page, action: string, status: string) {
  await post(page, `work-${action}`, `${flow}preview`);
  const r = await post(page, 'work-confirm', `${flow}change`);
  const result = await r.json();
  expect(result.execution || result.state).toBe(status);
  await expect(control(page, 'work-preview')).toBeHidden();
  return result;
}

// 完成第一版草稿、提交并核对下载原文。
async function submit(page: Page) {
  await sign(page, people[0]);
  await control(page, 'work-new').click();
  await control(page, 'work-scope').selectOption('0');
  await control(page, 'work-kind').selectOption('DEPARTMENT');
  await control(page, 'work-code').fill(`WF-${sample}`);
  await control(page, 'work-name').fill(`集团培训部-${sample}`);
  await control(page, 'work-date').fill(stamp(0).slice(0, 10));
  await control(page, 'work-evidence').selectOption('1122');
  await control(page, 'work-justification').fill('隔离环境模拟组织设立');
  await post(page, 'work-save', `${flow}change`);
  const result = await act(page, 'SUBMIT', 'PENDING');
  expect(result.acceptNo).toBeTruthy();
  const next = page.waitForEvent('download');
  await post(page, 'work-file', `${flow}file`);
  const file = await next;
  expect(await readFile(await file.path(), 'utf8')).toBe(
    '合成集团组织设立依据，限工作流隔离验收。',
  );
  await capture(page, 'submitted');
  return result.caseId as string;
}

// 不复用经办会话，独立审批、查询事件。
async function approve(page: Page, id: string) {
  await sign(page, people[1]);
  await control(page, 'work-tab-pending').click();
  await control(page, `work-open-${id}`).click();
  await expect(control(page, 'work-file')).toBeHidden();
  await capture(page, 'pending');
  await act(page, 'APPROVE', 'READY');
  await control(page, 'work-events').click();
  await expect(control(page, 'work-detail')).toContainText('提交审批');
  await capture(page, 'approved');
}

// 回读最新版本再执行，最后确认原组织管理中只有一条新增记录。
async function apply(page: Page, id: string) {
  await control(page, 'work-refresh').click();
  await control(page, `work-open-${id}`).click();
  const r = await act(page, 'DISPATCH', 'APPLIED');
  expect(r.resultRef).toMatch(/^org:\d+$/u);
  await expect(control(page, 'work-detail')).toContainText('已生效');
  await capture(page, 'applied');
  return Number(r.resultRef.split(':')[1]);
}

// 组织管理使用按日树，实际可见路径、稳定节点和前一日的状态都需核对。
async function verifyTree(page: Page, orgId: number) {
  const title = `集团培训部-${sample}`;
  const pending = page.waitForResponse((r) =>
    isCall(r, 'GET', 'enterprise-org/tree'),
  );
  await page.goto(host + paths['org-units']);
  const response = await pending;
  expect(response.status()).toBe(200);
  const tree = await response.json();
  const visible = tree.items.filter(
    (v: { node: { name: string } }) => v.node.name === title,
  );
  expect(visible).toHaveLength(1);
  expect(Number(visible[0].node.id)).toBe(orgId);
  await under(page, title, '天沐餐饮集团');
  await capture(page, 'org');
  await verifyPrevious(page, title);
}

// 原单生效日和前一日分别查验。
async function verifyPrevious(page: Page, title: string) {
  const input = control(page, 'org-day');
  const day = await input.inputValue();
  const date = new Date(`${day}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() - 1);
  const next = page.waitForResponse((r) =>
    isCall(r, 'GET', 'enterprise-org/tree'),
  );
  await input.fill(date.toISOString().slice(0, 10));
  const response = await next;
  expect(response.status()).toBe(200);
  await expect(branch(page, title)).toHaveCount(0);
  await capture(page, 'previous');
  await control(page, 'org-today').click();
  await expect(branch(page, title)).toBeVisible();
}

test('三方独立登录，组织原单经审批执行并核对附件和原树', async ({
  browser,
  page,
}) => {
  const maker = await account(page, people[0], [
    '发起下级新增',
    '组织申请送审',
    '下载组织证明',
  ]);
  const admin = await browser.newPage();
  const config = await browser.newPage();
  const owner = await browser.newPage();
  const checker = await browser.newPage();
  try {
    const handler = await account(admin, people[1], [
      '批准组织变更',
      '组织办理审计',
    ]);
    const ruleId = await publish(config);
    const id = await submit(owner);
    await approve(checker, id);
    const orgId = await apply(owner, id);
    await verifyTree(config, orgId);
    await evidence({ caseId: Number(id), handler, maker, orgId, ruleId });
  } finally {
    await Promise.all(
      [admin, config, owner, checker].map(async (p) => p.close()),
    );
  }
});
