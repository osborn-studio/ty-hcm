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

test('R2 P12 P22 原确认人临时停用恢复', async ({ page }) => {
  test.skip(!['exit-right', 'move-right'].includes(mode ?? ''));
  const exit = mode === 'exit-right';
  await (exit ? signal('cut') : nextDay());
  await login(page, 'reviewer_second');
  await openPage(page, exit ? 'personnel/exit' : 'personnel/move');
  const row = page
    .locator('tr[rowid]')
    .filter({ hasText: exit ? '合成离职员' : '合成调店员' });
  await expect(row.first()).toBeVisible();
  await expect(row.first()).toContainText(exit ? '待确认' : '待生效');
  await fresh(page, (p) => status(p, false));
  await fresh(page, denied);
  await fresh(page, (p) => status(p, true));
  await fresh(page, (p) => scope(p, false));
});

// 启用不会恢复原直授。逐次取当前范围，不能把页面还没加载当成旧授权已失效。
async function scope(page: Page, granted: boolean) {
  await login(page, 'reviewer_second');
  await expect(page.locator('[data-personal=count]')).toBeVisible();
  const expand = button(page, '展开全部');
  if (await expand.isVisible()) await expand.click();
  const rows = page.locator('[data-personal=row]');
  const target = rows.filter({
    hasText:
      mode === 'exit-right' ? /确认离职/ : /调动|调店|调岗|transfer_execute/,
  });
  if (granted) {
    await expect(target.first()).toBeVisible();
    await expect(target.first()).not.toContainText(
      /term_execute|pay_execute|transfer_execute|secondment_execute/,
    );
  } else {
    await expect(target).toHaveCount(0);
    await expect(
      page.getByText(mode === 'exit-right' ? '员工离职' : '员工异动', {
        exact: true,
      }),
    ).toHaveCount(0);
  }
}

// 先独立核查已重授的范围与菜单，入口 404 单独记录，不与原直接授权未恢复混为一项。
test('R2 P12 P22 原确认人重新授权后有菜单和入口', async ({ page }) => {
  test.skip(!['exit-right', 'move-right'].includes(mode ?? ''));
  await signal('regrant');
  await scope(page, true);
  const exit = mode === 'exit-right';
  const title = exit ? '员工离职' : '员工异动';
  await expect(page.getByText(title, { exact: true }).first()).toBeVisible();
  await openPage(page, exit ? 'personnel/exit' : 'personnel/move');
  await expect(page.getByText(/找不到页面|页面不存在|404/).first()).toHaveCount(
    0,
  );
  await expect(
    page
      .locator('tr[rowid]')
      .filter({ hasText: exit ? '合成离职员' : '合成调店员' })
      .first(),
  ).toBeVisible();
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
