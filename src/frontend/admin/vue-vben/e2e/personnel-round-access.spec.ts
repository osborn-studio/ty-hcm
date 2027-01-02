// 恢复资格后必须从实际业务页继续，不能只凭授权面板判成功。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import {
  applicant,
  button,
  choose,
  login,
  openPage,
} from './personnel/browser';
import { confirmExit } from './personnel/exit';
import { nextDay } from './personnel/lifecycle';
import { execute } from './personnel/moves';
import { entry, fresh, round, signal } from './personnel/retest';

const mode = round();

// 找到原确认人所在的页码，固定列与主表按行号关联。
async function editor(page: Page) {
  await login(page, 'operator');
  await openPage(page, 'opm/user/list');
  const rows = page.locator('tr[rowid]:visible');
  await expect(rows.first()).toBeVisible();
  const target = rows.filter({ hasText: 'reviewer_second' }).first();
  for (const n of ['2', '3']) {
    if (await target.isVisible()) break;
    await page.getByText(n, { exact: true }).last().click();
    await page.waitForLoadState('networkidle');
  }
  await expect(target).toBeVisible();
  const id = await target.getAttribute('rowid');
  await page.locator(`tr[rowid="${id}"]`).getByTestId('edit').last().click();
  await expect(
    page.getByTestId('field-username').locator('input').first(),
  ).toHaveValue('reviewer_second');
}

// 预检与确认必须先后完成，保留同一成员身份。
async function status(page: Page, enabled: boolean) {
  await editor(page);
  const action = page
    .locator('[data-identity]')
    .filter({ hasText: enabled ? /启\s*用|恢\s*复/ : /停\s*用/ });
  await action.first().click();
  await page.getByTestId('user-reason').fill('核对临时停用前后原单执行资格');
  await page.getByTestId('save').first().click();
  await page.getByTestId('user-confirm').first().click();
  await expect(page.getByTestId('user-confirm')).toHaveCount(0);
}

// 只接受停用后的明确拒绝。超时、账号出错或网络错误不算通过。
async function denied(page: Page) {
  const response = page.waitForResponse((r) =>
    r.url().endsWith('/admin/v1/login'),
  );
  const attempt = login(page, 'reviewer_second');
  await expect(attempt).rejects.toThrow();
  const receipt = await response;
  expect(receipt.status()).toBe(401);
  await expect(page.locator('input[type=password]')).toBeVisible();
}

// 停用和恢复都在当天做，和正式环境一样只有一个时间，次日再回来办原单。
test('R2 P12 P22 原确认人临时停用恢复', async ({ page }) => {
  test.skip(!['exit-right', 'move-right'].includes(mode ?? ''));
  // 先看到菜单和这一页，后面的“没有”才说明确实被收回。
  await fresh(page, granted);
  await fresh(page, (p) => status(p, false));
  await fresh(page, denied);
  await fresh(page, (p) => status(p, true));
  await fresh(page, revoked);
});

// 原确认人要办的页面。
const target = mode === 'exit-right' ? 'personnel/exit' : 'personnel/move';
const missing = /未找到页面/; // 没有权限的地址统一显示这一页

// 打开原确认人的清单，返回这次要办的那一行。
async function original(page: Page) {
  await openPage(page, target);
  await expect(page.getByText(missing)).toHaveCount(0);
  const row = page
    .locator('tr[rowid]')
    .filter({ hasText: mode === 'exit-right' ? '合成离职员' : '合成调店员' })
    .first();
  await expect(row).toBeVisible();
  return row;
}

// 停用前和重新授权后，都能从“更多”看到自己能管的范围。
async function ownScopes(page: Page) {
  await page.getByTestId('nav-more').click();
  await page.locator('main a[href$="#/app/my-scopes"]').click();
  await expect(
    page.getByRole('heading', { level: 1, name: '我的授权范围' }),
  ).toBeVisible();
  await expect(page.locator('[data-personal="row"]').first()).toBeVisible();
}

// 有授权时从“办理”进得去。“办理”下有几页时在下一行列出。
async function granted(page: Page) {
  await login(page, 'reviewer_second');
  await page.getByTestId('nav-handle').click();
  const entry = page
    .locator('[data-testid=main-nav] a, [data-testid=sub-nav] a')
    .and(page.locator(`[href$="/app/${target}"]`));
  await expect(entry.first()).toBeVisible();
  await ownScopes(page);
  if (mode === 'exit-right') {
    await original(page);
    return;
  }
  // 只有确认权的人，异动单到生效日才列给他，当天先核对这一页打得开。
  await openPage(page, target);
  await expect(
    page.getByRole('heading', { name: '没有要办的异动' }),
  ).toBeVisible();
}

// 启用不会恢复原直授。这个人只有直授，收回后一个账套都进不去，登录后只剩本人的“我的资料”。
async function revoked(page: Page) {
  await login(page, 'reviewer_second');
  await expect(page).toHaveURL(/#\/app\/my-profile$/);
  await closed(page, '这个账号还没有对应的员工档案，请联系 HR。');
  // 从收藏夹直接打开原来的地址也一样，只说明没有账套，不能露出原单和原来的授权范围。
  for (const path of [target, 'my-scopes']) {
    const address = new URL(`/#/app/${path}`, page.url()).href;
    await page.goto('about:blank');
    await page.goto(address);
    await expect(page).toHaveURL(/#\/app\/books$/);
    await closed(page, '现在没有可用的账套');
  }
}

// 出现说明才算读完，不能把页面还没加载当成旧授权已失效。
async function closed(page: Page, reason: string) {
  await expect(page.getByText(reason, { exact: true })).toBeVisible();
  // 只剩“我的”一个入口，点开是本人的资料，别的页面都没有。
  const links = page.getByTestId('main-nav').getByRole('link');
  await expect(links).toHaveCount(1);
  await expect(links).toHaveAttribute('href', /#\/app\/my-profile$/);
  await expect(page.getByTestId('nav-handle')).toHaveCount(0);
  await expect(page.locator('tr[rowid]')).toHaveCount(0);
}

// 先核对重新授权后的菜单和原单，再到办理日看原单能不能办。
test('R2 P12 P22 原确认人重新授权后有菜单和入口', async ({ page }) => {
  test.skip(!['exit-right', 'move-right'].includes(mode ?? ''));
  const exit = mode === 'exit-right';
  await signal('regrant');
  await fresh(page, granted);
  await (exit ? signal('cut') : nextDay());
  await login(page, 'reviewer_second');
  await expect(await original(page)).toContainText(exit ? '待确认' : '待生效');
});

test('R2 P12 P22 原确认人重授后办理原单', async ({ page }) => {
  test.skip(!['exit-right', 'move-right'].includes(mode ?? ''));
  await (mode === 'exit-right'
    ? confirmExit(page, '合成离职员')
    : execute(page, {
        kind: '调店或调岗',
        person: '调店',
        proof: '接收岗位',
        receive: true,
      }));
});

// 对已可领取的旧行推进两天，验证文件过期和失去权限是不同原因。
test('R2 P19 文件过期领取不显示撤权', async ({ page }) => {
  test.skip(mode !== 'export');
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '导出').first().click();
  await expect(page.getByText('选择要导出的列')).toBeVisible();
  await button(page, '导出').last().click();
  const row = page
    .getByRole('dialog')
    .locator('tbody tr')
    .filter({ hasText: '花名册' })
    .first();
  const download = row.getByRole('button', { name: /^下\s*载$/ });
  await expect
    .poll(async () => {
      const check = row.getByRole('button', { name: '核对结果' });
      if ((await check.isVisible()) && (await check.isEnabled()))
        await check.click();
      return (await download.isVisible()) && (await download.isEnabled());
    })
    .toBe(true);
  await signal('later');
  let received = false;
  page.on('download', () => {
    received = true;
  });
  await download.click();
  await expect(row).toContainText('已过期');
  await expect(row).not.toContainText(/范围变化|范围已变化/);
  expect(received).toBe(false);
});

// 逾期前在本人入口预存草稿，切换填报人后不得丢失原用字。
async function ownDraft(page: Page, save: boolean) {
  await login(page, await applicant());
  await page.getByRole('button', { name: /去填写|继续填写/ }).click();
  const field = page.locator('#entry-name');
  if (save) {
    await field.fill('合成填报员');
    const reply = page.waitForResponse((r) =>
      r.url().endsWith('/my-entry/save'),
    );
    await button(page, '保存').click();
    const saved = await reply;
    expect(saved.status()).toBe(200);
  }
  await expect(field).toHaveValue('合成填报员');
}

test('R2 P60 逾期切回本人后草稿保留再取消', async ({ page }) => {
  test.skip(mode !== 'overdue');
  await fresh(page, (p) => ownDraft(p, true));
  await signal('next');
  const row = await entry(page, '合成填报员');
  await expect(row).toContainText('待填写');
  await row.getByRole('button', { name: '改为代录' }).click();
  await choose(page, 'proxyKind', '本人不方便用电脑');
  await button(page, '确定').last().click();
  await expect(page.getByText('代录说明', { exact: true })).toBeVisible();
  await button(page, '改回本人填写').last().click();
  await button(page, '确定').last().click();
  await expect(row.getByRole('button', { name: '改为代录' })).toBeVisible();
  await fresh(page, (p) => ownDraft(p, false));
  await row.getByRole('button', { name: '取消办理' }).click();
  await page.locator('textarea:visible').fill('本人已确认不再办理本次入职');
  await button(page, '确定取消合成填报员的入职吗？').click();
  await expect(row).toContainText('已取消');
  await page.reload();
  await expect(
    row.getByRole('button', { name: '按原内容重新填写' }),
  ).toBeVisible();
});
