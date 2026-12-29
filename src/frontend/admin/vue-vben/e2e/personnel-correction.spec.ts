// 图 39、40 误合并拆回和姓名更正退回重送。只在扩展样本上办理。
import type { Page } from '@playwright/test';

import { Buffer } from 'node:buffer';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { syntheticImage } from './personnel/applicant';
import { button, desktop, login, openPage, shot } from './personnel/browser';
import {
  approve,
  executePair,
  filterHandled,
  pending,
} from './personnel/lifecycle';
import { returnRequest } from './personnel/moves';

desktop();
test.skip(process.env.PER_MOVE_MATRIX !== '1', '扩展验收专用');

// 姓名修改不能在送审阶段提前生效。
async function rename(page: Page, reason: string) {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成异动员').click();
  await button(page, '修改姓名或证件').click();
  const dialog = page.getByRole('dialog').last();
  await dialog.locator('input.ant-input').first().fill('合成更名员');
  await dialog.locator('input.ant-input').last().fill(reason);
  await attachProof(page);
  await shot(page, '40-证明');
  await button(page, '提交审批').click();
  await expect(dialog.getByRole('status')).toContainText('审批中');
}

// 退回重送也重新提交现场合成的证明。
async function attachProof(page: Page) {
  const dialog = page.getByRole('dialog').last();
  const data = await syntheticImage(page, 'PROOF');
  await dialog
    .locator('input[type=file]')
    .first()
    .setInputFiles({
      buffer: Buffer.from(data, 'base64'),
      mimeType: 'image/png',
      name: 'proof.png',
    });
  await expect(dialog.getByText('已上传')).toBeVisible();
}

test('资料首次更正', async ({ page }) => {
  await rename(page, '依据合成证明更正姓名');
});
test('资料更正退回', async ({ page }) => {
  await pending(page, '姓名证件更正');
  await returnRequest(page, '更正姓名');
});
test('资料更正重送', async ({ page }) => {
  await rename(page, '已核实补充证明并确认姓名');
});
test('资料更正同意', async ({ page }) => {
  await pending(page, '姓名证件更正');
  await expect(
    page.getByText('合成更名员', { exact: true }).first(),
  ).toBeVisible();
  const shown = page.waitForResponse((r) =>
    r.url().endsWith('/original/shown'),
  );
  await button(page, '证明材料').click();
  const response = await shown;
  expect(response.status()).toBe(200);
  await expect(page.locator('canvas:visible')).toHaveCount(1);
  await page.keyboard.press('Escape');
  await approve(page, '姓名证件更正', '40-审批');
});
test('资料更正回读', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成更名员').click();
  await expect(page.getByRole('dialog').last()).toContainText('合成更名员');
  await shot(page, '40-更名生效');
});

// 误合并后按各段记录的原归属选择，保留原号和账号。
test('拆回申请', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成归档乙').first().click();
  await page.getByRole('button', { name: /更多\s*﹀/ }).hover();
  await page.getByText('撤销误合并', { exact: true }).first().click();
  await prepareSplit(page);
  await shot(page, '39-拆回清单');
  await ownership(page);
  await button(page, '提交审批').click();
  await expect(page.getByText('已提交审批').first()).toBeVisible();
});

// 已有待补证申请时先恢复原单，避免重复发起。
async function prepareSplit(page: Page) {
  await page.locator('textarea:visible').last().waitFor();
  const resume = page.getByRole('button', { name: /待补证.*重新核实/ });
  if (await resume.isVisible()) await resume.click();
  else {
    await page
      .locator('textarea:visible')
      .last()
      .fill('经核对为错误合并，按各自原始任职和账号拆回');
    await button(page, '核对两份档案').click();
  }
  await expect(
    page.getByText('请逐条选择属于谁，全部选完才能提交。'),
  ).toBeVisible();
}

// 核对原号提示，错误选择一律不得送审。
async function ownership(page: Page) {
  const records = page
    .locator('tr')
    .filter({ has: page.getByRole('radio', { name: /属于工号/ }) });
  await expect(records).toHaveCount(6);
  for (const record of await records.all()) {
    const radios = record.getByRole('radio');
    await radios.first().check();
    if (await record.getByRole('alert').isVisible()) {
      await expect(button(page, '提交审批')).toBeDisabled();
      await radios.last().check();
    }
    await expect(record.getByRole('alert')).toHaveCount(0);
  }
  const checks = page.getByRole('switch', { name: '已核实本人和归属' });
  await checks.first().click();
  await checks.last().click();
  await shot(page, '39-拆回核对');
}

// 同一对原档的两次审批分别核对，不沿用上次合并意见。
test('拆回独立审批', async ({ page }) => {
  await pending(page, '撤销误合并');
  await expect(page.getByText('撤销后的结果')).toBeVisible();
  await expect(page.getByText('合并后的影响')).toHaveCount(0);
  await expect(
    page.getByRole('checkbox', { name: '这份证件号码正确' }),
  ).toHaveCount(0);
  const verify = page.getByRole('checkbox', { name: '已独立核实这份档案' });
  await expect(verify).toHaveCount(2);
  await verify.first().check();
  await verify.last().check();
  await approve(page, '撤销误合并', '39-拆回审批');
});
test('拆回确认生效', async ({ page }) => {
  await executePair(page, '撤销误合并');
});

// 拆分后的两份员工详情保留各自工号。
test('拆回花名册', async ({ page }) => {
  await login(page);
  for (const [name, id] of [
    ['合成归档甲', 'ST00001'],
    ['合成归档乙', 'NT00001'],
  ] as const) {
    await openPage(page, 'personnel');
    await button(page, name).first().click();
    await expect(page.getByRole('dialog').last()).toContainText(id);
    await shot(page, `39-拆回-${name}`);
    await page.reload();
  }
});

// 两个方向均办理完成后按中文事项单独筛选。
for (const [matter, kind] of [
  ['合并档案', 'MERGE'],
  ['撤销误合并', 'SPLIT'],
] as const) {
  test(`已办事项筛选-${matter}`, async ({ page }) => {
    await filterHandled(page, matter, kind);
  });
}
