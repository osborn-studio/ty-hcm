// 仅对本机隔离开发库执行。测试保留带随机后缀的归档角色与审计历史。
import type { Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import process from 'node:process';

import { expect, test } from '@playwright/test';

test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  viewport: { height: 900, width: 1440 },
});
test.setTimeout(110_000);

const name = `验收店长${randomUUID().slice(0, 6)}`;

// 与用户相同，从登录表单进入后台。
async function login(page: Page) {
  const { PLAT_ADMIN, PLAT_PASSWORD } = process.env;
  if (!PLAT_ADMIN || !PLAT_PASSWORD) throw new Error('缺少本机测试账号');
  await page.goto('http://127.0.0.1:5666/#/auth/login');
  await page.locator('input').first().fill(PLAT_ADMIN);
  await page.locator('input[type=password]').fill(PLAT_PASSWORD);
  await page.locator('input[type=password]').press('Enter');
  await expect(page).toHaveURL(/#\/hcm\/roles$/, { timeout: 30_000 });
  await expect(page.getByText('预设保护', { exact: true })).toHaveCount(4);
}

// 显式等待实际接口成功，页面内容另行检查。
async function invoke(page: Page, label: string, action: string) {
  const response = page.waitForResponse(
    (res) => res.url().endsWith(`/admin/v1/hcm/roles/${action}`),
    { timeout: 12_000 },
  );
  await page.getByRole('button', { exact: true, name: label }).click();
  const result = await response;
  expect(result.status()).toBe(200);
}

// 先验证取消，再用另一次预览保存。
async function draft(page: Page, cancel: boolean) {
  await page.getByRole('button', { name: '新增自定义角色' }).click();
  await page.getByPlaceholder('输入 1 至 64 个字符').fill(name);
  await page.getByPlaceholder('说明该角色负责的工作').fill('核对本店排班');
  await invoke(page, '预览影响', 'preview');
  await expect(page.getByText('影响人数', { exact: true })).toBeVisible();
  if (cancel) {
    await page.getByRole('button', { name: /取\s*消/ }).click();
    await expect(page.getByText('影响人数', { exact: true })).toHaveCount(0);
    return;
  }
  await invoke(page, '确认保存草稿', 'change');
  await expect(row(page)).toContainText('草稿');
}

function row(page: Page) {
  return page.locator('tr').filter({ hasText: name }).first();
}

// 每次必须重新预览，并逐行核对回读状态。
async function transition(page: Page, command: string, expected: string) {
  const label = new RegExp([...command].join(String.raw`\s*`));
  await row(page).getByRole('button', { name: label }).click();
  if (command === '停用' || command === '归档') {
    await page.getByPlaceholder('说明此次调整的原因').fill('本地验收完成');
  }
  if (command === '编辑') {
    await page.getByPlaceholder('说明该角色负责的工作').fill(expected);
  }
  await invoke(page, '预览影响', 'preview');
  await invoke(
    page,
    command === '编辑' ? '确认修改' : `确认${command}`,
    'change',
  );
  await expect(row(page)).toContainText(expected);
}

test('平台登录、取消、草稿、编辑、启停、复启与归档持久化', async ({ page }) => {
  await login(page);
  await draft(page, true);
  await page.reload();
  await expect(
    page.getByText('普通员工', { exact: true }).first(),
  ).toBeVisible();
  await expect(row(page)).toHaveCount(0);
  await draft(page, false);
  await transition(page, '编辑', '管理本店排班');
  await transition(page, '启用', '已启用');
  await transition(page, '停用', '已停用');
  await transition(page, '启用', '已启用');
  await transition(page, '停用', '已停用');
  await transition(page, '归档', '已归档');
  await page.reload();
  await expect(row(page)).toContainText('已归档');
  await expect(row(page).getByRole('button')).toHaveCount(0);
});
