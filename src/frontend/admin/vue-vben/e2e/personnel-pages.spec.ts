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
  // 固定列及非活动页签会保留隐藏副本，只验当前可见区域。
  const content = page
    .locator(':visible')
    .and(page.getByText(title, { exact: false }))
    .first();
  await content.waitFor({ timeout: 4000 }).catch(() => undefined);
  await page
    .getByText('正在加载', { exact: true })
    .first()
    .waitFor({ state: 'hidden' });
  await page.waitForLoadState('networkidle');
  await shot(page, figure);
  await expect(content).toBeVisible();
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

// 尚未填写的原单仍需让获准经办人按发单姓名辨认。
test('图10 待填写单展示发单时的姓名', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成填报员' });
  await expect(row).toContainText('待填写');
});

// 核验单和到岗单均为本人提交，不依赖其他浏览器用例成功。
test('图13 经办人逐项核验', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成核验员' })
    .getByRole('button', { name: /^核\s*验$/ })
    .click();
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
  await expect(button(page, '同意')).toBeVisible();
  await inspect(page, '24', '处理单据');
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
  await expect(
    page.getByText('合成月薪组', { exact: true }).first(),
  ).toBeVisible();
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
  await matrixLabels(page);
  await page.getByText('一店', { exact: true }).first().click();
  await inspect(page, '52', '沿用公司设置');
  await page.getByText('修改记录', { exact: true }).first().click();
  await inspect(page, '54', '修改人');
});

// 正式矩阵的职责和资料均需有可辨认的业务名称。
async function matrixLabels(page: Page) {
  await expect(page.locator('thead th div')).toHaveText([
    '经办 HR',
    '审批人',
    '门店负责人',
    '到岗确认人',
    '员工本人',
  ]);
  await expect(page.getByText('资料名称待核对')).toHaveCount(0);
  await expect(
    page.locator('th[scope=row]').filter({ hasText: '证件号码' }),
  ).toBeVisible();
}

// 门店负责人只能查看到岗所需的资料，不能看到员工银行卡。
test('图18 门店负责人能查验一店员工的证件', async ({ page }) => {
  await login(page, 'reviewer_store');
  await openPage(page, 'personnel/entry');
  await button(page, '确认到岗').click();
  await inspect(page, '18-store', '实际到岗日期');
  const panel = page.getByRole('dialog');
  await expect(panel.getByText('身份证两面')).toBeVisible();
  await expect(panel.getByText(/银行卡|工资金额/)).toHaveCount(0);
});

// 另一名 HR 和接收店负责人均未获分配这张待审批原单。
for (const user of ['reviewer_second', 'reviewer_receiver']) {
  test(`图22 ${user} 的待办不含他人审批任务`, async ({ page }) => {
    await login(page, user);
    await openPage(page, 'workbench/pending');
    await inspect(page, `22-${user}`, '我的待办');
    await expect(page.getByText('合成审批员')).toHaveCount(0);
    await expect(button(page, '处理')).toHaveCount(0);
  });
}

// 无授权账号停留在平台选账页，不能出现人事菜单。
test('无权账号不显示员工关系或人员资料', async ({ page }) => {
  await login(page, 'reviewer_plain');
  await inspect(page, 'no-access', '这个账号还没有对应的员工档案，请联系 HR。');
  // 只有本人这一个入口，别的页面都没有。
  const links = page.getByTestId('main-nav').getByRole('link');
  await expect(links).toHaveCount(1);
  await expect(links).toHaveAttribute('href', /#\/app\/my-profile$/);
  await expect(
    page.getByText(/员工关系|员工入职|花名册|合成核验员/),
  ).toHaveCount(0);
});
