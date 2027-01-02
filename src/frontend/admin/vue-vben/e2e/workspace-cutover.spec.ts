// 仅在 0011 离线演练副本上复验 827b13e5。全程使用新会话，不重放任何写请求。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { rowAction } from './directory-row.tools';
import { capture, control, paths, row } from './holo-directory.tools';

const base = 'http://127.0.0.1:5681/#';
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 960, width: 1440 },
});
test.setTimeout(90_000);

// 重新登录、多账套选账，确认首页没有沿用原菜单。
async function login(page: Page) {
  const user = process.env.PLAT_ADMIN;
  const secret = process.env.PLAT_PASSWORD;
  if (!user || !secret) throw new Error('缺少独立演练凭据');
  await page.goto(`${base}/auth/login`);
  await page.locator('input').first().fill(user);
  const password = page.locator('input[type=password]');
  try {
    await password.fill(secret);
  } catch {
    throw new Error('口令控件不可用');
  }
  await password.press('Enter');
  await control(page, 'book-1').click();
  await expect(control(page, 'workbench-book')).toBeVisible({
    timeout: 30_000,
  });
  await expect(page).toHaveURL(`${base}/app/workbench`);
}

// 旧收藏不得把创建参数转交给新入口。撤销权的原因和另一项独立授权应保留。
async function grants(page: Page) {
  await page.goto(`${base}/hcm/accounts?action=CREATE`);
  await expect(page).toHaveURL(base + paths.users);
  await page.locator('.ant-pagination-item-2:visible').click();
  await rowAction(row(page, 'checker_827b13e5'), 'access-detail');
  await expect(control(page, 'access-current')).toBeVisible();
  const records = page.getByTestId('direct-record');
  const approval = records.filter({ hasText: '批准组织变更' });
  await expect(approval).toHaveCount(1);
  await expect(approval).toContainText('已撤销');
  await expect(approval).toContainText('切换回退复验 205963-0011');
  await expect(approval.getByTestId('direct-revoke')).toHaveCount(0);
  const audit = records.filter({ hasText: '组织办理审计' });
  await expect(audit).toHaveCount(1);
  await expect(audit).not.toContainText('已撤销');
  await capture(page, 'grants');
}

// 角色入口同时显示企业自建角色和初始化预设。
async function roles(page: Page) {
  await page.goto(`${base}/hcm/roles?action=CREATE`);
  await expect(page).toHaveURL(base + paths.roles);
  await expect(row(page, 'HR 专员')).toBeVisible();
  await expect(row(page, '门店店长')).toBeVisible();
  await capture(page, 'roles');
}

// 固定核对两日已批准的事实，不能以今天的组织覆盖历史。
async function history(page: Page) {
  await page.goto(base + paths['org-units']);
  const date = control(page, 'org-day');
  await expect(row(page, '集团培训部-827b13e5')).toBeVisible();
  await date.fill('2026-12-19');
  await expect(row(page, '滨江店')).toContainText('云松品牌');
  await expect(page.getByTestId('org-review')).toHaveCount(0);
  await capture(page, 'history');
  await date.fill('2026-12-20');
  await expect(row(page, '滨江店')).toContainText('云溪品牌');
  await expect(row(page, '集团培训部-827b13e5')).toBeVisible();
  await capture(page, 'current');
}

test('旧版与候选版重登后，撤权、原审批事实和跨日改隶均保留', async ({
  page,
}) => {
  await login(page);
  // 遗留首页也要清掉旧写操作参数，避免在恢复版重放创建意图。
  await page.goto(`${base}/hcm/home?action=CREATE`);
  await expect(page).toHaveURL(`${base}/app/workbench`);
  await expect(control(page, 'workbench-book')).toBeVisible();
  await grants(page);
  await roles(page);
  await history(page);
});
