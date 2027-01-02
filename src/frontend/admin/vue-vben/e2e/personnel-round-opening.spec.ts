// P01、44、104。互斥只认同一在职现档、同一模板的对照，禁止用无关人员代替。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { button, choose, login, openPage } from './personnel/browser';
import { day, fresh, local, round } from './personnel/retest';

const mode = round();
const name = '合成归档甲';

// 同一份补缺名单在乙发单前必须可送核。
async function preview(page: Page, file: string) {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '录入在职员工').click();
  const response = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-opening/preview'),
  );
  await page
    .locator('input[type=file]')
    .setInputFiles(local(`tmp/${file}.xlsx`));
  const reply = await response;
  expect(reply.status()).toBe(200);
  // protobuf 省略零计数。只保存三项白名单内的非敏感汇总，不输出工作簿。
  const { eligible = 0, invalid = 0, state } = await reply.json();
  if (
    /^(?:ELIGIBLE|INVALID)$/.test(state) &&
    Number.isInteger(eligible) &&
    Number.isInteger(invalid)
  )
    test.info().annotations.push({
      description: [state, eligible, invalid].join('/'),
      type: 'summary',
    });
  return { eligible, invalid, state };
}

// 检查人组数量和独立待核状态。
async function submit(page: Page, n: number) {
  await button(page, `把 ${n} 人交给另一位 HR 核对`).click();
  await expect(
    page.getByText(`已送交 ${n} 人`, { exact: false }),
  ).toBeVisible();
}

// 通过真实人员工作台读取待核批次。
async function pending(page: Page) {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  await button(page, '核对在职员工名单').click();
  await button(page, '查看').click();
}

// 使用甲公司正式生效员工本人身份，乙公司新岗位和上级来自已发布的组织。
async function second(page: Page) {
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '发起入职').click();
  await page.locator('#entry-name').fill(name);
  await page.locator('#entry-login').fill('joiner1');
  await choose(page, 'company', '合成乙公司');
  // 侧栏里有两个日期框，填入职日期这一个。
  await page.locator('#entry-start').click();
  const today = await day();
  await page.locator(`.ant-picker-cell[title="${today}"]:visible`).click();
  await choose(page, 'store', '一店');
  await choose(page, 'position');
  await choose(page, 'supervisor', '合成上级');
  await choose(page, 'employment', '全职');
  await page.locator('#entry-noProbation').check();
  await choose(page, 'payGroup');
  await page.locator('#entry-amount').fill('6300');
  await button(page, '核对本人账号').click();
  await expect(
    page.getByText(/已核实|沿用原登录|已找到本人的原账号/).first(),
  ).toBeVisible();
  const use = page.getByRole('checkbox', { name: /joiner1/ });
  if (await use.isVisible()) await use.check();
  await expect(button(page, '发给员工填写')).toBeEnabled();
}

// 核对回执及最终界面，其他拒绝原因不能证明目标冲突。
async function issue(page: Page, blocked: boolean) {
  await second(page);
  await button(page, '发给员工填写').click();
  const reply = page.waitForResponse((r) => r.url().endsWith('/drafts/issue'));
  await button(page, '确认').click();
  const receipt = await reply;
  expect(receipt.status()).toBe(blocked ? 409 : 200);
  await (blocked
    ? expect(
        page
          .getByText(/在办|在职名单|正在办理|已更新|单据已变化|不能重复发起/)
          .first(),
      ).toBeVisible()
    : expect(
        page
          .locator('tr.vxe-body--row')
          .filter({ hasText: name })
          .filter({ hasText: '待填写' }),
      ).toHaveCount(1));
}

// 先送核后发单，拒绝发单后原单仍应可核对。
test('R2 P104 甲先送核阻止乙发单', async ({ page }) => {
  test.skip(mode !== 'first');
  expect(await preview(page, 'same')).toEqual({
    eligible: 1,
    invalid: 0,
    state: 'ELIGIBLE',
  });
  await submit(page, 1);
  await fresh(page, (p) => issue(p, true));
  await fresh(page, async (p) => {
    await pending(p);
    await expect(p.getByText(name, { exact: true }).first()).toBeVisible();
  });
});

// 先独立预检排除原号、证件或组织错误，再发乙单后用同一张表重新检查并尝试提交。
test('R2 P104 乙发单前置独立可送核', async ({ page }) => {
  test.skip(mode !== 'second');
  expect(await preview(page, 'same')).toEqual({
    eligible: 1,
    invalid: 0,
    state: 'ELIGIBLE',
  });
  await expect(button(page, '把 1 人交给另一位 HR 核对')).toBeEnabled();
});

// 即使独立对照失败也保留乙发单现场，分组仍判失败。
test('R2 P104 乙先发单阻止甲送核', async ({ page }) => {
  test.skip(mode !== 'second');
  await issue(page, false);
  await fresh(page, checkConflict);
  await fresh(page, async (p) => {
    await login(p, 'independent_checker');
    await openPage(p, 'workbench/pending');
    await expect(p.getByPlaceholder('请输入姓名或工号')).toBeVisible();
    await p.waitForLoadState('networkidle');
    await button(p, '核对在职员工名单').click();
    await expect(
      p.getByText('没有符合条件的员工', { exact: true }),
    ).toBeVisible();
    await expect(button(p, '查看')).toHaveCount(0);
  });
});

// 预检或落单任一阶段可以阻止，但必须有可见拒绝且不得产生待核组。
async function checkConflict(page: Page) {
  const result = await preview(page, 'same');
  const send = button(page, '把 1 人交给另一位 HR 核对');
  if (result.state === 'ELIGIBLE') {
    const response = page.waitForResponse((r) =>
      r.url().endsWith('/enterprise-personnel-opening/submit'),
    );
    await send.click();
    const receipt = await response;
    expect(receipt.status()).toBe(409);
  } else {
    expect(result).toEqual({ eligible: 0, invalid: 1, state: 'INVALID' });
    await expect(send).toHaveCount(0);
  }
  await expect(
    page.getByText(/冲突|在办|入职办理|已更新|检查结果已变化/).first(),
  ).toBeVisible();
  await expect(page.getByText(/已送交 1 人/)).toHaveCount(0);
}

// 同名两人两份工号，必须逐人通过并实际入册。
test('R2 P01 P44 同名双行一起核准', async ({ page }) => {
  test.skip(mode !== 'pair');
  expect(await preview(page, 'pair')).toEqual({
    eligible: 2,
    invalid: 0,
    state: 'ELIGIBLE',
  });
  await submit(page, 2);
  await fresh(page, async (p) => {
    await pending(p);
    const options = p.getByRole('radio', { name: '无误' });
    await expect(options).toHaveCount(2);
    for (const option of await options.all()) await option.check();
    await button(p, '确认 2 人进入花名册').click();
    await button(p, '确定').click();
    await expect(p.getByText(/让 2 人进入花名册吗/)).toHaveCount(0);
  });
  await page.reload();
  const rows = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成双名员' });
  for (const id of ['0101', '0102'])
    await expect(rows.filter({ hasText: id })).toHaveCount(1);
});

// 负例单独成库，同人重复及跨公司卡不一致均应整组拦截。
for (const file of ['duplicate', 'mismatch', 'passport']) {
  test(`R2 P44 P104 预检拒绝 ${file}`, async ({ page }) => {
    test.skip(mode !== 'invalid');
    expect(await preview(page, file)).toEqual({
      eligible: 0,
      invalid: 1,
      state: 'INVALID',
    });
    await expect(button(page, '把 1 人交给另一位 HR 核对')).toHaveCount(0);
  });
}

// 两位候选时不默认选第一人。下载后按同一账套预发凭据导入，先核对单据状态再转代录。
test('R2 P57 批量登记未选上级', async ({ page }) => {
  test.skip(mode !== 'supervisor');
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '批量导入').click();
  await page.getByRole('spinbutton').fill('2');
  const download = page.waitForEvent('download');
  await button(page, '下载模板').click();
  const saved = await download;
  expect(saved.suggestedFilename()).toMatch(/\.xlsx$/);
  await page
    .locator('input[type=file]')
    .setInputFiles(local('tmp/supervisor.xlsx'));
  await button(page, '先导入可以的 1 人').click();
  await button(page, '确定导入').click();
  await expect(page.getByText('已导入 1 人')).toBeVisible();
  await button(page, '去看等员工的').click();
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成多选员' });
  await expect(row).toContainText('待填写');
  await row.getByRole('button', { name: '改用工安排' }).click();
  await supervisorChoices(page);
});

// 既要证明候选实际存在，还要证明没有预选。
async function supervisorChoices(page: Page) {
  const field = page
    .locator('.ant-select-selector')
    .filter({ has: page.locator('#entry-supervisor') });
  await expect(field).toBeVisible();
  await expect(field.locator('.ant-select-selection-item')).toHaveCount(0);
  await field.click();
  const options = page.locator('.ant-select-item-option:visible');
  await expect(options.filter({ hasText: '合成上级' })).toHaveCount(1);
  await expect(options.filter({ hasText: '合成归档乙' })).toHaveCount(1);
}
