// 从预约离职到截止、交接、清除和恢复。对照首轮失效原单，不凭后台行数判通过。
import type { Locator, Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { button, login, openPage } from './personnel/browser';
import {
  approveChange,
  confirmExit,
  exitRow,
  submitChange,
  submitExit,
  submitReplacement,
} from './personnel/exit';
import { approve, pending } from './personnel/lifecycle';
import { salaryShown } from './personnel/masked';
import { day, fresh, pick, round, signal } from './personnel/retest';

const mode = round();
const leaver = '合成离职员';

// 从合并后的详情按雇主区分两份工作，提交后必须在当前窗直接看到列表。
test('R2 P13 并档选择工作离职后回原列表', async ({ page }) => {
  test.skip(!['merge-a', 'merge-b'].includes(mode ?? ''));
  const first = mode === 'merge-a';
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成归档乙').first().click();
  await page
    .getByRole('tab', { name: first ? '合成甲公司' : '合成乙公司' })
    .click();
  await expect(page.getByRole('dialog').last()).toContainText(
    first ? 'ST00001' : 'NT00001',
  );
  await button(page, '办理离职').click();
  await expect(page.getByText('现在的情况')).toBeVisible();
  await pick(page, await day());
  await page.locator('.ant-select-selector:visible').last().click();
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '个人原因' })
    .click();
  await page
    .locator('textarea:visible')
    .first()
    .fill('核对当前公司和最后工作日');
  await submitExit(page, '合成归档乙', '13-并档离职');
});

// 原截止执行前发起取消，跨日后仍要按原日期停权。只有原经办补核以后才能批准。
test('R2 P93 跨日取消须补核', async ({ page }) => {
  test.skip(mode !== 'cross');
  const row = await exitRow(page, leaver);
  await row.getByRole('button', { name: '取消离职' }).click();
  await submitChange(page, '93-取消');
  await expect(row).toContainText('审批中');
  await signal('cut');
  await fresh(page, async (p) => {
    await login(p);
    await openPage(p, 'personnel');
    await expect(button(p, '合成上级')).toBeVisible();
    await expect(button(p, leaver)).toHaveCount(0);
  });
  await fresh(page, recheck);
  await fresh(page, (p) => approveChange(p, leaver, '取消离职', '93-补核批准'));
  await fresh(page, async (p) => {
    await login(p);
    await openPage(p, 'personnel');
    await expect(button(p, leaver)).toBeVisible();
  });
});

// 补核以当前生效的入职和工资卡为依据，重新打开原单。
async function recheck(page: Page) {
  const row = await exitRow(page, leaver);
  await expect(row).toContainText(await day());
  const act = page.getByRole('button', { name: /补记核查结果|补核/ });
  if (!(await act.isVisible()))
    await row.getByRole('button', { name: /查\s*看/ }).click();
  await act.click();
  const dialog = page.getByRole('dialog').last();
  await expect(dialog).toBeVisible();
  const field = dialog.locator('textarea:visible');
  if (await field.count()) await field.fill('已核对当前在职范围、编制及现卡');
  await dialog.locator('.ant-btn-primary').last().click();
  await expect(act).toHaveCount(0);
}

// 交接按实际页面录入依据，每一次保存后都确认按钮消失再继续。
async function finish(page: Page, items: Locator) {
  const action = items.getByRole('button', { name: '更新交接' });
  const count = await action.count();
  expect(count).toBeGreaterThan(0);
  await action.first().click();
  const dialog = page.getByRole('dialog').last();
  const yes = dialog.getByRole('radio', { name: '已完成' });
  await expect(
    dialog.locator('textarea:visible,input.ant-input:visible').first(),
  ).toBeVisible();
  if (await yes.count()) await yes.check();
  for (const field of await dialog
    .locator('textarea:visible,input.ant-input:visible')
    .all())
    await field.fill('合成凭据已核实并完成交接');
  await button(page, '保存').last().click();
  await expect(action).toHaveCount(count - 1);
}

// 先结六项，余一项分别为工资、争议。暂缓不能伪装成已清除。
async function settle(page: Page, last: boolean) {
  const row = await exitRow(page, leaver);
  await row.getByRole('button', { name: '更新交接' }).click();
  await expect(page.getByText('工资结清', { exact: true })).toBeVisible();
  // 只数弹出的清单。后面的名单行也会写“争议还没核对”，混在一起会多数一行。
  const all = page
    .getByRole('dialog')
    .last()
    .locator('tr')
    .filter({ hasText: /工资结清|排班|争议|支援|余额|费用|假期/ });
  const key = mode === 'salary' ? '工资结清' : '争议';
  const items = last
    ? all.filter({ hasText: key })
    : all.filter({ hasNotText: key });
  const n = last ? 1 : 6;
  await expect(items.getByRole('button', { name: '更新交接' })).toHaveCount(n);
  for (let i = 0; i < n; i++) await finish(page, items);
  await expect.soft(row).toContainText(last ? /7\s*\/\s*7/ : /6\s*\/\s*7/);
}

// 两类材料分别取原件并等到回执。每次关闭查看器后再取下一张。
async function readBoth(page: Page, box: Locator) {
  for (const [title, action] of [
    ['银行卡照片', /^查\s*看$/],
    ['身份证照片', /^双\s*面$/],
  ] as const) {
    const field = box.locator('dt').filter({ hasText: title }).locator('..');
    const link = field.getByRole('button', { name: action });
    await expect(link).toHaveCount(1);
    const shown = page.waitForResponse((r) =>
      r.url().endsWith('/material/shown'),
    );
    await link.click();
    await expect(page.locator('canvas:visible')).toHaveCount(1);
    const receipt = await shown;
    expect(receipt.status()).toBe(200);
    await page.keyboard.press('Escape');
    await expect(page.locator('canvas:visible')).toHaveCount(0);
  }
}

// 末日次日起满六个月。溢出时取下月一日，次日重扫也不能改写实际清除日期。
async function clearedDates(box: Locator) {
  const start = new Date(await day(1));
  const date = start.getUTCDate();
  start.setUTCMonth(start.getUTCMonth() + 6);
  if (start.getUTCDate() !== date) start.setUTCDate(1);
  const expected = `已清除 · ${start.toISOString().slice(0, 10)}`;
  for (const title of ['银行卡号', '证件号码']) {
    const value = box
      .locator('dt')
      .filter({ hasText: title })
      .locator('..')
      .locator('dd');
    await expect(value).toHaveCount(1);
    // 失败信息只比较布尔值，防止显示未清除的号码。
    const text = await value.innerText();
    expect(text.trim() === expected).toBe(true);
  }
}

// 从花名册的已离职名单打开这份工作的详情。
async function leaverDetail(page: Page) {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '已离职').click();
  await button(page, leaver).first().click();
  const box = page.getByRole('dialog').last();
  await expect(box).toContainText('ST00003');
  return box;
}

// 清除后不再有原件、证号和卡号，仍保留工资与原工号。
async function original(page: Page, cleared: boolean) {
  const box = await leaverDetail(page);
  if (!cleared) return readBoth(page, box);
  await expect(box).toContainText(/已按规定清除|已清除/);
  await salaryShown(box, '6,300.00 元/月');
  await expect(
    box.getByRole('button', { name: /^查\s*看$|^双\s*面$/ }),
  ).toHaveCount(0);
  await clearedDates(box);
}

// 办结后后台每分钟复查一次，这里补跑一轮就看结果。再独立重扫同日及次日，即时失败不能跳过后两次读取。
test('R2 P82 P88 暂缓和即时清除', async ({ page }) => {
  test.skip(!['dispute', 'salary'].includes(mode ?? ''));
  await signal('cut');
  await confirmExit(page, leaver);
  await fresh(page, (p) => settle(p, false));
  await signal('before');
  await fresh(page, (p) => original(p, false));
  await signal('due');
  await fresh(page, (p) =>
    holdReason(p, mode === 'salary' ? '工资还没核对' : '争议还没核对'),
  );
  await fresh(page, held);
  await fresh(page, (p) => settle(p, true));
  await signal('due');
  await fresh(page, (p) => original(p, true));
});

// 暂缓原因只看离职单的这一格，行内“更新交接”按钮也有“交接”两个字，不能拿来充数。
async function holdReason(page: Page, reason: string) {
  const row = await exitRow(page, leaver);
  const text = row.getByText(/^暂缓清除/);
  await expect(text).toHaveText(new RegExp(`^暂缓清除\\s+${reason}$`));
  await expect(row).not.toContainText('预计清除日');
}

// 到期还没结清的，原件不再从员工详情打开，也不能写成已清除。工资和工号照常显示。
async function held(page: Page) {
  const box = await leaverDetail(page);
  await salaryShown(box, '6,300.00 元/月');
  await expect(
    box.getByRole('button', { name: /^查\s*看$|^双\s*面$/ }),
  ).toHaveCount(0);
  await expect(box).not.toContainText(/银行卡照片|身份证照片|已清除/);
}

for (const checkpoint of ['due', 'after']) {
  test(`R2 P82 清除重扫 ${checkpoint}`, async ({ page }) => {
    test.skip(!['dispute', 'salary'].includes(mode ?? ''));
    await signal(checkpoint);
    await original(page, true);
  });
}

// 取消原单与清除任务使用同一天作为基准，逐次单独读取。
for (const checkpoint of ['keep', 'expired']) {
  test(`R2 P81 推进取消原单 ${checkpoint}`, async () => {
    test.skip(!['cancelled', 'cancelled-late'].includes(mode ?? ''));
    await signal(checkpoint);
  });
}

test('R2 P14 P72 截止后确认离职', async ({ page }) => {
  test.skip(!['retain', 'settle'].includes(mode ?? ''));
  await signal('cut');
  await confirmExit(page, leaver);
});

// 一项都没核对就到了清除日。原件要关、数据要留，原离职单上的原因由下一步核对。
test('R2 P82 未交接推进到清除日', async ({ page }) => {
  test.skip(mode !== 'retain');
  await signal('before');
  await fresh(page, (p) => original(p, false));
  await signal('due');
  await fresh(page, held);
});

// 已核失权后提出替代。在办时不得改期、取消或再提替代。
async function replaceExit(page: Page) {
  const row = await exitRow(page, leaver);
  await expect(row).toContainText(await day());
  await row.getByRole('button', { name: '申请替代' }).click();
  await submitReplacement(page, '106-替代');
  await expect(row).toContainText('审批中');
  await expect(
    row.getByRole('button', { name: /申请替代|改日期|取消离职/ }),
  ).toHaveCount(0);
  return row;
}

// 批准后原安排封存，替代安排只由独立确认人于次日办理。
test('R2 P106 永久失权替代后批准', async ({ page }) => {
  test.skip(mode !== 'replace');
  await replaceExit(page);
  await fresh(page, async (p) => {
    await pending(p, leaver);
    await approve(p, leaver, '106-核准');
  });
  await page.reload();
  const rows = page.locator('tr.vxe-body--row').filter({ hasText: leaver });
  await expect(rows.filter({ hasText: '已取消' })).toHaveCount(1);
  await signal('cut');
  await fresh(page, async (p) => {
    await login(p, 'reviewer_second');
    await openPage(p, 'personnel/exit');
    const ready = p
      .locator('tr.vxe-body--row')
      .filter({ hasText: leaver })
      .filter({ hasText: '待确认' });
    await expect(ready).toHaveCount(1);
    await ready.getByRole('button', { name: '确认离职' }).click();
    await button(p, '确认离职').last().click();
    await expect(ready).toHaveCount(0);
  });
});

// 替代撤回后另提取消，必须重新送审，跨日无截止且本人仍在册。
test('R2 P106 P112 永久失权替代后撤回再取消', async ({ page }) => {
  test.skip(mode !== 'withdraw-replace');
  const row = await replaceExit(page);
  await row.getByRole('button', { name: '撤回修改' }).click();
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: '撤回修改' })
    .click();
  await expect(row.getByRole('button', { name: '申请替代' })).toBeEnabled();
  await row.getByRole('button', { name: '取消离职' }).click();
  await submitChange(page, '112-取消');
  await expect(row.getByRole('button', { name: '申请替代' })).toHaveCount(0);
  await fresh(page, (p) => approveChange(p, leaver, '取消离职', '112-批准'));
  await signal('next');
  await page.reload();
  await expect(row).toContainText('已取消');
  await openPage(page, 'personnel');
  await expect(button(page, leaver)).toHaveCount(1);
});
