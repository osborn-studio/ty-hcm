// 图 42～44 审批与执行在不同浏览器会话，用实际日期核对工作变更。
import type { Page } from '@playwright/test';

import type { Change } from './personnel/moves';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';
import {
  approve,
  filterHandled,
  nextDay,
  pending,
} from './personnel/lifecycle';
import { salaryShown } from './personnel/masked';
import {
  actionOn,
  checkDetail,
  checkRelation,
  detail,
  draft,
  execute,
  previousDay,
  returnRequest,
  stopChange,
  submitChange,
} from './personnel/moves';

desktop();
test.skip(process.env.PER_MOVE_MATRIX !== '1', '需要扩展异动样本');

// 一人一单避免在办记录改变其他类型的资格。
const rows: Change[] = [
  { kind: '转正', person: '转正', proof: '正式' },
  { kind: '晋升', person: '晋升', proof: '合成领班' },
  { kind: '调店或调岗', person: '调岗', proof: '合成领班' },
  { kind: '调店或调岗', person: '调店', proof: '接收岗位', receive: true },
  { kind: '变更用工类型', person: '用工', proof: '合成兼职组' },
  { kind: '临时支援', person: '支援', proof: '接收岗位', receive: true },
  { kind: '增加兼岗', person: '兼岗', proof: '合成领班' },
  { kind: '调店或调岗', person: '跨司', proof: '合成店员乙' },
  { kind: '调薪', person: '撤回', proof: '6300.00' },
  { kind: '调薪', person: '取消', proof: '6300.00' },
];
const endings: Change[] = [
  { kind: '支援提前结束', person: '支援', proof: '接收岗位' },
  { kind: '结束兼岗', person: '兼岗', proof: '合成领班' },
];

// 登记一类发起、接收、审批用例。
function register(row: Change) {
  const name = `合成${row.person}员`;
  const scenario = `${row.person}-${row.kind}`;
  test(`扩展送审-${scenario}`, async ({ page }) => {
    await draft(page, row);
    await submitChange(page, row);
  });
  if (row.person === '撤回') return;
  if (row.person === '转正') resubmit(row);
  if (row.receive) receive(name, scenario);
  test(`扩展终审-${scenario}`, async ({ page }) => {
    await pending(page, name);
    if (row.person === '转正')
      await expect(
        page.getByText('已核实试用期考评结果并与员工确认').first(),
      ).toBeVisible();
    await approve(page, name, `25-${scenario}`);
  });
}

// 必须先完成所有单据的首次提交与独立审批，再推进至次日。
function effect(row: Change) {
  const scenario = `${row.person}-${row.kind}`;
  test(`扩展执行-${scenario}`, async ({ page }) => {
    await nextDay();
    await execute(page, row);
  });
  test(`扩展回读-${scenario}`, async ({ page }) => {
    await checkDetail(page, row);
  });
}

// 退回后只核对修改同一稿，终审放在重送完成以后。
function resubmit(row: Change) {
  test('扩展退回转正', async ({ page }) => {
    await pending(page, '合成转正员');
    await returnRequest(page, '转正');
  });
  test('扩展重送转正', async ({ page }) => {
    await login(page);
    await openPage(page, 'personnel/move');
    await actionOn(page, row, '修改');
    const reason = page.locator('textarea:visible').last();
    await expect(reason).toHaveValue('经双方核实办理转正');
    await reason.fill('已核实试用期考评结果并与员工确认');
    await submitChange(page, row);
  });
}

// 先送审所有次日生效单，再由两人取消独立样本。
for (const row of rows) register(row);
for (const action of ['撤回', '提出取消', '确认取消']) {
  test(`扩展原单-${action}`, async ({ page }) => {
    const row = rows.find(
      (r) => r.person === (action === '撤回' ? '撤回' : '取消'),
    );
    if (!row) throw new Error('未选中本单');
    await stopChange(page, row, action);
  });
}

// 取消后失去执行入口，经办人另行核对原单的最终进度和员工待遇。
for (const [person, status] of [
  ['取消', '已取消'],
  ['撤回', '待提交'],
] as const) {
  test(`扩展检查-${person}`, async ({ page }) => {
    await login(page);
    await openPage(page, 'personnel/move');
    const source = page
      .locator('tr[rowid]')
      .filter({ hasText: `合成${person}员` })
      .first();
    await expect(source).toContainText(status);
    await shot(page, `41-检查${person}`);
    await detail(page, person);
    await salaryShown(page.getByRole('dialog').last(), '6,300.00 元/月');
  });
}

// 支援和兼岗执行后才有可选择的结束记录。
for (const row of rows.filter((r) => !['取消', '撤回'].includes(r.person)))
  effect(row);
for (const row of endings) {
  register(row);
  effect(row);
}

// 接收店确认只处理本人待办，随后重新登录独立审批人。
function receive(name: string, scenario: string) {
  test(`扩展接收-${scenario}`, async ({ page }) => {
    await pending(page, name, 'reviewer_receiver');
    await button(page, '确认接收').click();
    const result = page.waitForResponse((r) =>
      r.url().endsWith('/approvals/change'),
    );
    await page.locator('.ant-popover:visible .ant-btn-primary').click();
    const receipt = await result;
    expect(receipt.status()).toBe(200);
    await expect(button(page, '确认接收')).toHaveCount(0);
  });
}

// 提前结束沿用异动工作流，筛选时只显示结束单。
test('已办事项筛选-支援提前结束', async ({ page }) => {
  await filterHandled(page, '支援提前结束', 'END_SUPPORT');
});

// 在新会话分别查变更生效日和前一日，避免命中上一页快照。
for (const previous of [false, true]) {
  test(`扩展用工按日核对-${previous ? '生效前' : '生效日'}`, async ({
    page,
  }) => {
    await checkRelation(page, previous);
  });
}

// 审批后、执行前先取当天。执行后用相同原始日复核旧岗位与旧工资。
if (process.env.PER_CHECK_DAYS === '1') {
  for (const previous of [false, true]) {
    test(`异动按日复核-${previous ? '回看原日' : '执行以前'}`, async ({
      page,
    }) => {
      await login(page);
      await openPage(page, 'personnel');
      const moved = button(page, '合成调店员');
      await expect(moved).toBeVisible();
      if (previous) await previousDay(page);
      const row = page.locator('tr[rowid]').filter({ has: moved }).first();
      await expect(row).toContainText('一店');
      await expect(row).toContainText('合成店员');
      await expect(row).not.toContainText('接收岗位');
      await button(page, '合成异动员').click();
      const detail = page.getByRole('dialog').last();
      await salaryShown(detail, '6,300.00 元/月');
      await expect(detail).not.toContainText('7,100.00 元/月');
      await shot(page, previous ? '44-回看原日' : '44-执行以前');
    });
  }
}

// 从页面头像退出，不直接写入登录状态。
async function signOut(page: Page) {
  await page
    .locator('[aria-haspopup=menu]:has(.rounded-full .size-8)')
    .first()
    .click();
  await shot(page, '切换账号');
  await page.getByRole('menuitem', { name: /退出登录/ }).click();
  await button(page, '确认').click();
  await page.waitForURL(/\/auth\/login/);
}

// 用同一浏览器退出经办账号。换成执行人后不带入上一人的详情与发起资格。
if (process.env.PER_CHECK_DAYS === '1') {
  test('同窗退出经办后换执行人', async ({ page }) => {
    await login(page);
    await detail(page, '异动');
    const drawer = page.getByRole('dialog').last();
    await expect(button(page, '办理异动')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(drawer).toHaveCount(0);
    await signOut(page);
    await login(page, 'reviewer_second');
    await openPage(page, 'personnel/move');
    // 一级标题写情况。这个人没有单子，读完后写没有要办的。
    await expect(
      page.getByRole('heading', { level: 1, name: '没有要办的异动' }),
    ).toBeVisible();
    await expect(button(page, '办理异动')).toHaveCount(0);
    await expect(page.getByRole('dialog')).toHaveCount(0);
  });
}

// 两个角色均在确认页，只有一份变更可被接受。晚到的预览也可以直接被拒绝。
async function decisionStatus(page: Page) {
  const result = await page.waitForResponse(
    (r) =>
      r.url().endsWith('/approvals/change') ||
      (!r.ok() && r.url().endsWith('/approvals/preview')),
  );
  return result.status();
}

// 先让双方都看到原单，再同时确认，按胜方核对刷新后的进度。
async function raceDecisions(page: Page, checker: Page) {
  const submit = page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /^撤\s*回$/ });
  await expect(submit).toBeEnabled();
  const [one, two] = await Promise.all([
    decisionStatus(page),
    decisionStatus(checker),
    submit.click(),
    checker.locator('.ant-popover:visible .ant-btn-primary').click(),
  ]);
  expect([one, two]).toEqual(expect.arrayContaining([200, 409]));
  await page.reload();
  const record = page
    .locator('tr[rowid]')
    .filter({ hasText: '合成撤回员' })
    .first();
  await expect(record).toContainText(one === 200 ? '待提交' : '待生效');
}

// 独立使用专门的撤回样本，和普通矩阵中的单人撤回用例分库执行。
if (process.env.PER_CHECK_DAYS === '1') {
  test('两人同时处理异动审批和撤回', async ({ browser, page }) => {
    const checker = await browser.newPage();
    try {
      await pending(checker, '合成撤回员');
      await button(checker, '同意').click();
      await login(page);
      await openPage(page, 'personnel/move');
      const row = rows.find((r) => r.person === '撤回');
      if (!row) throw new Error('缺少撤回样本');
      await actionOn(page, row, '撤回');
      await raceDecisions(page, checker);
    } finally {
      await checker.close();
    }
  });
}
