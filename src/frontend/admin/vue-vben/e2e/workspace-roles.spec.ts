// 仅在 0006 隔离候选上验证。从真实预设复制、启用、分配、撤回和归档。
import type { Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { pageName, rowAction } from './directory-row.tools';
import {
  capture,
  control,
  fill,
  input,
  isCall,
  paths,
  pick,
  row,
  sample,
  save,
} from './holo-directory.tools';

const host = 'http://127.0.0.1:5676/#';
const title = `业务核对员-${sample}`;
const code = `review_${sample}`;
const member = `角色验收-${sample}`;
const source = 'HR 专员';
const path = 'enterprise-roles';

test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 900, width: 1440 },
});
test.setTimeout(160_000);

// 对独立账套样本登录，凭据只在本次浏览器输入。
async function login(page: Page) {
  const { PLAT_ADMIN: admin, PLAT_PASSWORD: secret } = process.env;
  if (!admin || !secret) throw new Error('缺少企业角色联验凭据');
  page.setDefaultTimeout(18_000);
  await page.goto(`${host}/auth/login`);
  await page.locator('input').first().fill(admin);
  const password = page.locator('input[type=password]');
  try {
    await password.fill(secret);
  } catch {
    throw new Error('未能填写测试口令');
  }
  await password.press('Enter');
  await control(page, 'book-1').click();
  await expect(control(page, 'workbench-book')).toBeVisible();
  await page.goto(host + paths.roles);
  await expect(row(page, source)).toBeVisible();
}

// 通过详情抽屉进入当前角色允许的动作。
async function action(page: Page, kind: string, name = title) {
  await row(page, name).getByTestId('role-detail').click();
  await page.locator(`[data-role-action="${kind}"]:visible`).click();
}

// 预览与确认分两次处理，逐项核对服务器响应。
async function confirm(page: Page, template = false) {
  const endpoint = template ? `${path}/template` : path;
  await control(page, 'role-reason').fill('隔离样本核准操作');
  const preview = page.waitForResponse((r) =>
    isCall(r, 'POST', `${endpoint}/preview`),
  );
  await control(page, 'role-preview').click();
  const reviewed = await preview;
  expect(reviewed.status()).toBe(200);
  await expect(control(page, 'role-impact')).toBeVisible();
  const accepted = page.waitForResponse((r) =>
    isCall(r, 'POST', `${endpoint}/apply`),
  );
  await control(page, 'role-confirm').click();
  const applied = await accepted;
  expect(applied.status()).toBe(200);
  await expect(control(page, 'role-confirm')).toBeHidden();
}

// 需要本机样本的 HR 专员已经恢复核准的本人排班权限。
async function duplicate(page: Page) {
  await action(page, 'COPY', source);
  await control(page, 'role-name').fill(title);
  await control(page, 'role-code').fill(code);
  await control(page, 'role-description').fill('核准查看本人排班');
  await confirm(page);
  await expect(control(page, 'rule-until')).toBeVisible();
  await capture(page, 'roles-copy');
  await confirm(page, true);
  await expect(row(page, title)).toContainText('草稿');
  await transition(page, 'ENABLE', '已启用');
}

// 每次启停、归档都需要独立预览，明确检查回读状态。
async function transition(page: Page, kind: string, state: string) {
  await action(page, kind);
  await confirm(page);
  await expect(row(page, title)).toContainText(state);
}

// 用户编辑页分配新建自定义角色，密码仅由当前隔离样本持有。
async function assign(page: Page) {
  await page.goto(host + paths.users);
  await expect(pageName(page)).toHaveText('用户管理');
  await control(page, 'create').click();
  await fill(page, 'username', `role_${sample}`);
  await fill(page, 'realname', member);
  await fill(page, 'password', randomUUID());
  await pick(page, 'roleIds', title);
  await save(page, 'users');
  await page.goto(host + paths.roles);
  await checkMember(page, true);
}

// 角色成员页验证分配与停用后的状态。复启不得自动恢复旧关系。
async function checkMember(page: Page, present: boolean) {
  await rowAction(row(page, title), 'members');
  // 平时显示办理按钮，点核对目录关系才有勾选框。清单分页，再按姓名查。
  await control(page, 'member-directory').click();
  await input(page, 'member-search').fill(member);
  const box = page.getByRole('checkbox', { name: new RegExp(member, 'u') });
  await expect(box).toBeVisible();
  await expect(box).toBeChecked({ checked: present });
  await capture(page, present ? 'roles-member' : 'roles-reenabled');
  await control(page, 'member-close').click();
  await expect(control(page, 'role-members')).toBeHidden();
}

// 测试只操作随机创建的样本。预设不接受生命周期修改。
test('自定义角色的复制、成员分配、启停和归档', async ({ page }) => {
  await login(page);
  await duplicate(page);
  await assign(page);
  await transition(page, 'DISABLE', '已停用');
  await transition(page, 'ENABLE', '已启用');
  await checkMember(page, false);
  await transition(page, 'DISABLE', '已停用');
  await transition(page, 'ARCHIVE', '已归档');
  await page.reload();
  await expect(row(page, title)).toContainText('已归档');
  await capture(page, 'roles-archived');
});
