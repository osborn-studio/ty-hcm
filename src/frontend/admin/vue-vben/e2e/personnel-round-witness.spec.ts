// P52 代录、独立审批、到店补核三人分开进行，审批前本人只看未确认单。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { button } from './personnel/browser';
import { approve, pending } from './personnel/lifecycle';
import { verifyAgain } from './personnel/rehire';
import { entry, fresh, inspect, round, sign } from './personnel/retest';

const mode = round();
const employee = '合成填报员';

// 代录人自己核验后由独立审批人看确认状态和身份证原件。
test('R2 P52 代录后未确认送审', async ({ page }) => {
  test.skip(mode !== 'witness');
  const row = await entry(page, employee);
  await row.getByRole('button', { name: /核\s*验/ }).click();
  await verifyAgain(page);
  await button(page, '核验通过，提交审批').click();
  // 本人还没确认时先说明后果，再由代录人决定是否继续。
  const ask = page.getByRole('dialog').last();
  await expect(ask).toContainText('本人还没有确认这些资料');
  await expect(button(page, '先等本人确认')).toBeVisible();
  await button(page, '继续提交').click();
  await expect(button(page, '撤回审批')).toBeVisible();
  await fresh(page, async (p) => {
    await pending(p, employee);
    await expect.soft(p.getByText(/本人未确认/).first()).toBeVisible();
    await expect.soft(p.getByText(/本人不方便用电脑/).first()).toBeVisible();
    await expect.soft(p.locator('canvas:visible').first()).toBeVisible();
    await approve(p, employee, '52-代录审批');
  });
});

// 已到岗可隐藏或不可用。须先有当面核对提示，明确没有可提交的入口。
test('R2 P52 未当面不能到岗', async ({ page }) => {
  test.skip(mode !== 'witness');
  const row = await entry(page, employee);
  await row.getByRole('button', { name: '确认到岗' }).click();
  await expect(
    page.getByText(/本人确认或完成当面核对后/).first(),
  ).toBeVisible();
  await expect(
    page.getByRole('button', { disabled: false, name: '已到岗' }),
  ).toHaveCount(0);
});

// 每一份证卡均须有显示回执，不能依赖上传时的预览。
async function originals(page: Page) {
  for (const name of [/身份证两面\s*1/, /银行卡照片\s*1/]) {
    const shown = page.waitForResponse((r) =>
      r.url().endsWith('/material/shown'),
    );
    await page.getByRole('button', { name }).last().click();
    await expect(page.locator('canvas:visible')).toHaveCount(1);
    const reply = await shown;
    expect(reply.status()).toBe(200);
    await page.keyboard.press('Escape');
    await expect(page.locator('canvas:visible')).toHaveCount(0);
  }
}

// 当面逐项核对并回读，随后才允许亲验入册。
test('R2 P52 当面核对后确认到岗', async ({ page }) => {
  test.skip(mode !== 'witness');
  const row = await entry(page, employee);
  await row.getByRole('button', { name: '与本人当面核对' }).click();
  await originals(page);
  const items = page
    .locator('button[aria-pressed=false]')
    .filter({ hasText: '本人已核对并认可' });
  const n = await items.count();
  expect(n).toBeGreaterThan(0);
  for (let i = 0; i < n; i++) await items.first().click();
  await page
    .locator('textarea:visible')
    .last()
    .fill('本人到店后已当面核实原件与信息相符');
  await button(page, '与本人当面核对').last().click();
  await page
    .locator('[role=dialog]:visible .ant-btn-primary:visible')
    .last()
    .click();
  await expect(row).toContainText('已当面核对');
  await fresh(page, async (p) => {
    await inspect(p, employee);
    await sign(p);
    await button(p, '已到岗').click();
    await expect(p.getByRole('heading', { name: '已入职' })).toBeVisible();
  });
});
