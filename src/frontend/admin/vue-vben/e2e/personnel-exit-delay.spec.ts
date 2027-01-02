// 图47，已确认的两份离职分别延后到未来或过去。每轮独占空库。
import type { Locator, Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';
import {
  approveChange,
  confirmExit,
  details,
  exitRow,
  later,
  start,
  submitChange,
  submitExit,
} from './personnel/exit';
import { approve, nextDay, pending } from './personnel/lifecycle';

desktop();
// 依次办理两份离职及其更正，同组共享原单与目标日期。
test.describe.configure({ mode: 'serial' });
test.skip(
  process.env.PER_EXIT_DELAY !== '1' ||
    process.env.PER_EXIT !== '1' ||
    process.env.PER_LIFECYCLE !== '1',
  '仅在离职延后专用账套启用',
);

// 用不同员工避免前一次更正干扰第二次。
const future = '合成离职员';
const past = '合成异动员';
const applicants = [future, past];

// 先分别发单和独立审批，原日均取本次入职日。
for (const name of applicants) {
  test(`日期延后原单发起 ${name}`, async ({ page }) => {
    await start(page, name);
    await details(page);
    await submitExit(page, name, `47-start-${name}`);
  });
  test(`日期延后原单同意 ${name}`, async ({ page }) => {
    await pending(page, name);
    await approve(page, name, `47-agree-${name}`);
  });
}

// 原最后工作日之后第三天办理，这样次日仍是过去日期。
test('日期延后跨日', async ({ page }) => {
  await nextDay();
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  for (const name of applicants)
    await expect(button(page, name)).toHaveCount(0);
});

// 已过原日，办完两份独立确认。
for (const name of applicants) {
  test(`日期延后确认离职 ${name}`, async ({ page }) => {
    await confirmExit(page, name);
  });
}

// 按原日期加四天为明天，加一天为前天；两次不得改到同一份原单。
const dates = new Map<string, string>();

// 日期切换与原最后工作日均以公司日历为准。
async function chooseDate(page: Page, day: string) {
  const field = page.locator('.ant-picker-input input:visible').last();
  await field.click();
  const date = page.locator(`.ant-picker-cell[title="${day}"]:visible`);
  // 日历画出来再判断，月末可能需要切到下一月。
  await expect(page.locator('.ant-picker-cell:visible').first()).toBeVisible();
  if ((await date.count()) === 0)
    await page.locator('.ant-picker-header-next-btn:visible').click();
  await date.first().click();
  await expect(field).toHaveValue(day);
}

// 延后申请在获批前仍然只有一份已确认离职。
async function postpone(page: Page, name: string) {
  const row = await exitRow(page, name);
  await expect(row).toContainText('已离职');
  const day = await later(row, name === future ? 4 : 1);
  dates.set(name, day);
  await row.getByRole('button', { name: '日期延后' }).click();
  await expect(page.getByText(`把${name}的离职日期延后`)).toBeVisible();
  await chooseDate(page, day);
  await submitChange(page, `47-postpone-${name}`);
  await expect(row).toContainText('审批中');
  await expect(row).toContainText('已离职');
}

// 两份更正都要以独立审批人登录核实，已办只筛选本次事项。
for (const name of applicants) {
  test(`日期延后申请 ${name}`, async ({ page }) => {
    await postpone(page, name);
  });
  test(`日期延后审批 ${name}`, async ({ page }) => {
    await approveChange(page, name, '离职日期延后', `47-approved-${name}`);
  });
}

// 原单保留新日期及办理指引，不再提供更正或清除信息。
async function historicalOrder(old: Locator, day: string) {
  await expect(old).toContainText(
    `离职日期已延后到${day}，请到新的待离职单办理`,
  );
  await expect(
    old.getByRole('button', {
      name: /改日期|取消离职|日期延后|撤销离职|确认离职/,
    }),
  ).toHaveCount(0);
  await expect(old).not.toContainText(/暂缓清除|预计清除/);
}

// 未来日期另立一张待确认单，旧单只能查看和更新交接。
test('日期延后至未来 原单为历史且新安排唯一', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/exit');
  const rows = page.locator('tr.vxe-body--row').filter({ hasText: future });
  await expect(rows).toHaveCount(2);
  const old = rows.filter({ hasText: '已取消' });
  const day = dates.get(future);
  expect(day).toBeTruthy();
  await shot(page, '47-postponed');
  await historicalOrder(old, String(day));
  const current = rows.filter({
    has: page.getByText('待离职', { exact: true }),
  });
  await expect(current).toHaveCount(1);
  await expect(current).toContainText(String(day));
  await expect(current.getByRole('button', { name: '改日期' })).toBeVisible();
});

// 新日仍早于今天时只补历史，没有第二张待确认单。
test('日期延后至过去 仅更新原离职最后工作日', async ({ page }) => {
  const row = await exitRow(page, past);
  await shot(page, '47-history');
  await expect(row).toContainText('已离职');
  await expect(row).toContainText(String(dates.get(past)));
  await expect(row.getByRole('button', { name: '确认离职' })).toHaveCount(0);
});

// 交叉复查两人分居不同页签，且仍用原工号。
test('日期延后名册恢复与保留历史', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, future)).toHaveCount(1);
  await expect(button(page, past)).toHaveCount(0);
  await expect(
    page.locator('tr').filter({ hasText: future }).first(),
  ).toContainText('ST00003');
  await shot(page, '47-active');
  await page.getByText('已离职', { exact: true }).first().click();
  await expect(button(page, past)).toHaveCount(1);
  await expect(button(page, future)).toHaveCount(0);
  const row = page.locator('tr').filter({ hasText: past }).first();
  await expect(row).toContainText('ST00002');
  await expect(row).toContainText(String(dates.get(past)));
  await shot(page, '47-left');
});
