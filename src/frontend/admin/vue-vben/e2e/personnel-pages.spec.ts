// 0018 · 使用彼此独立的正式单据，主线受阻也要验证各办理入口。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import {
  applicant,
  button,
  desktop,
  login,
  openPage,
  shot,
} from './personnel/browser';

desktop();

// 就绪后截图，即使断言不通过也保留带遮挡的比对证据。
async function inspect(page: Page, figure: string, title: string) {
  await page
    .getByText(title, { exact: false })
    .first()
    .waitFor({ timeout: 4000 })
    .catch(() => undefined);
  await page
    .getByText('正在加载', { exact: true })
    .first()
    .waitFor({ state: 'hidden' });
  await page.waitForLoadState('networkidle');
  await shot(page, figure);
  await expect(page.getByText(title, { exact: false }).first()).toBeVisible();
}

// 员工本人首页与本人资料。
test('图03、04 待入职员工仅办理自己的单据', async ({ page }) => {
  const ordinary: string[] = [];
  // 只记录普通成员接口名称，不留任何身份信息。
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (/\/(?:me|perm-codes|books)$/.test(path)) ordinary.push(path);
  });
  await login(page, await applicant());
  await expect(page).toHaveURL(/\/app\/my-entry$/);
  await expect(button(page, '去填写')).toBeVisible();
  await page.reload();
  await inspect(page, '03', '去填写');
  await expect(page.getByText('员工关系', { exact: true })).toHaveCount(0);
  await button(page, '去填写').click();
  await inspect(page, '04', '本人资料');
  await expect(page.locator('#entry-phone')).toBeEditable();
  expect(ordinary).toEqual([]);
});

// 核验单和到岗单均为本人提交，不依赖其他浏览器用例成功。
test('图13 经办人逐项核验', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '核验').click();
  await inspect(page, '13', '核验资料');
  await expect(page.getByText('核验结果', { exact: true })).toBeVisible();
});

test('图18 经办人查验到岗', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '确认到岗').click();
  await inspect(page, '18', '实际到岗日期');
  await expect(
    page.getByRole('checkbox', { name: /本人、证件/ }),
  ).toBeVisible();
});

// 审批仅使用独立账号。
test('图22、24 独立审批人的待办', async ({ page }) => {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  await inspect(page, '22', '合成审批员');
  await button(page, '处理').first().click();
  await inspect(page, '24', '处理单据');
  await expect(button(page, '同意')).toBeVisible();
});

// 同一 HR 可在两种工作台之间切换。
test('图27、28 已发起和已办理', async ({ page }) => {
  await login(page);
  await openPage(page, 'workbench/mine');
  await inspect(page, '27', '合成审批员');
  await openPage(page, 'workbench/handled');
  await inspect(page, '28', '处理日期');
});

// 核对当日花名册、详情和非在职页签。
test('图33、36 当日花名册和员工详情', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await inspect(page, '33', '合成上级');
  await button(page, '合成上级').click();
  await inspect(page, '36', '员工详情');
});

test('图34 待入职和已离职分开显示', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await page.getByText('待入职', { exact: true }).first().click();
  await inspect(page, '34', '合成报到员');
  await page.getByText('已离职', { exact: true }).first().click();
  await inspect(page, '34-empty', '没有符合条件的员工');
});

// 真实授权的导出入口与字段选项。
test('图49 花名册导出抽屉', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '导出').click();
  await inspect(page, '49', '导出花名册');
  await expect(page.getByText('选择要导出的列')).toBeVisible();
});

// 只有在任资料负责人可以读取权限设置和历史。
test('图51、52、54 资料负责人查看公司及门店设置', async ({ page }) => {
  await login(page);
  await openPage(page, 'roles/personnel-fields');
  await inspect(page, '51', '给哪里设置');
  // 正式矩阵的职责和资料均需有可辨认的业务名称。
  for (const role of [
    '经办 HR',
    '审批人',
    '门店负责人',
    '到岗确认人',
    '员工本人',
  ]) {
    await expect(
      page.locator('thead th').filter({ hasText: role }),
    ).toBeVisible();
  }
  await expect(page.getByText('资料名称待核对')).toHaveCount(0);
  await expect(
    page.locator('th[scope=row]').filter({ hasText: '证件号码' }),
  ).toBeVisible();
  await page.getByText('一店', { exact: true }).first().click();
  await inspect(page, '52', '沿用公司设置');
  await page.getByText('修改记录', { exact: true }).first().click();
  await inspect(page, '54', '修改人');
});
