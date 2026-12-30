// 仅补查已有验收记录未覆盖的提示和代录。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { enterProfile, material } from './personnel/applicant';
import {
  applicant,
  button,
  choose,
  desktop,
  login,
  openPage,
  shot,
} from './personnel/browser';

desktop();
// 导入缺上级与普通代录必须分别核对本人姓名。
const proxyName =
  process.env.PER_ROUND === 'supervisor' ? '合成多选员' : '合成填报员';
test.skip(
  process.env.PER_EXIT_DELAY !== '1' ||
    process.env.PER_EXIT !== '1' ||
    process.env.PER_LIFECYCLE !== '1',
  '只在独立补验账套使用',
);

// 图50 未选导出列时不创建任务。
test('图50 未选导出列', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '导出').click();
  await expect(page.getByText('选择要导出的列')).toBeVisible();
  const checked = page.locator('label input.accent-primary:checked');
  await expect(checked.first()).toBeVisible();
  // 由末尾依次取消，避开动态索引变化。
  const items = await checked.all();
  for (const item of items.reverse()) await item.uncheck();
  await expect(checked).toHaveCount(0);
  await button(page, '导出').last().click();
  await expect(page.getByText('请至少选一列')).toBeVisible();
  await shot(page, '50-empty');
});

// 图14 未开启外部识别时可人工核对。
test('图14 自动识别不可用', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成核验员' });
  await row.getByRole('button', { name: /核\s*验/ }).click();
  await expect(page.getByText('核验结果', { exact: true })).toBeVisible();
  await shot(page, '14-manual');
  await expect(page.getByText(/自动识别暂不可用/)).toBeVisible();
});

// 图12 必填项空白时不发单。
test('图12 发单前的必填提示', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '发起入职').click();
  await expect(page.locator('#entry-name')).toBeVisible();
  await button(page, '发给员工填写').click();
  await expect(page.getByText(/还有 10 项没填好/)).toBeVisible();
  await shot(page, '12-required');
});

// 图17 由原经办人把待填单转代录。
test('图17 经办改为代录', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  const row = page.locator('tr.vxe-body--row').filter({ hasText: proxyName });
  await expect(row).toContainText('待填写');
  await row.getByRole('button', { name: '改为代录' }).click();
  await choose(page, 'proxyKind', '本人不方便用电脑');
  await button(page, '确定').last().click();
  await expect(page.getByText('代录说明', { exact: true })).toBeVisible();
  await shot(page, '17-proxy');
  await expect(button(page, '完成代录，去核验')).toBeVisible();
});

// 图55 只预览收回权限对在办单据的影响，返回修改，不保存。
test('图55 公司权限预览阻止在办单失权', async ({ page }) => {
  await login(page);
  await openPage(page, 'roles/personnel-fields');
  const view = page
    .locator('tr')
    .filter({ hasText: '未入职的原因' })
    .locator('td')
    .nth(2)
    .getByRole('checkbox')
    .first();
  await expect(view).toBeChecked();
  await view.uncheck();
  await button(page, '查看改动并保存').click();
  await expect(page.locator('#field-change-reason')).toBeVisible();
  await shot(page, '55-hold');
  await expect(page.getByText('这项修改会让在办单据办不下去')).toBeVisible();
  await page.locator('#field-change-reason').fill('核对在办单据影响范围');
  await expect(button(page, '确认保存')).toBeDisabled();
  await button(page, '返回修改').click();
});

// 草稿成功并回读后再上传两份材料，分别确认不刷新页面就能重拍。
async function proxyProfile(page: Page) {
  await enterProfile(page, proxyName);
  const refreshed = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-verify/read'),
  );
  await button(page, '保存草稿').click();
  const response = await refreshed;
  expect(response.status()).toBe(200);
  await expect(page.getByText('草稿已保存')).toBeVisible();
  await page.getByRole('checkbox', { name: /一份文件/ }).check();
  await material(page, 'ID_BOTH');
  await material(page, 'BANK_CARD');
}

// 图17 完成代录并转入核验。
test('图17 代录资料与材料', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  const row = page.locator('tr.vxe-body--row').filter({ hasText: proxyName });
  await row.getByRole('button', { name: /^代\s*录$/ }).click();
  await proxyProfile(page);
  // 只勾选代录抽屉内的核对项，列表页签也有按下状态。
  const checks = await page
    .getByRole('dialog')
    .locator('button[aria-pressed=false]')
    .all();
  for (const check of checks.reverse()) await check.click();
  await button(page, '完成代录，去核验').click();
  await shot(page, '17-finish');
  await button(page, '确认').last().click();
  await expect(page.getByText('核验结果', { exact: true })).toBeVisible();
});

// 图09 本人核对代录内容，不能重复编辑资料。
test('图09 本人核对代录', async ({ page }) => {
  await login(page, await applicant());
  await expect(page.getByText('HR 已代你填写，请核对')).toBeVisible();
  await expect(button(page, '确认无误')).toBeVisible();
  await expect(button(page, '有误')).toBeVisible();
  await shot(page, '09-proxy');
  await expect(button(page, '去填写')).toHaveCount(0);
});
