// P53 两种持卡人风险。只在隔离环境生成图片，不输出证卡值或核验说明。
import type { Page } from '@playwright/test';

import { expect } from '@playwright/test';

import { button, login, openPage } from './browser';
import { sample, syntheticOriginal } from './ocr';

interface Review {
  hr: Page; // 经办人的独立登录页
  index: number; // 此轮发单序号
  openReview: (page: Page, index: number) => Promise<unknown>; // 核验页重新按权读取
  person: Page; // 填报人原登录页
  recognize: (count: number) => Promise<void>; // 触发本机后台任务
}

// 定位持卡人行，卡号和银行提示不能代替持卡人结论。
function holder(page: Page) {
  return page.locator('tr').filter({
    has: page.getByRole('rowheader', { exact: true, name: '持卡人' }),
  });
}

// 空说明与全空格都不能覆盖风险。明确他人卡时放弃覆盖。
async function manual({ hr, index }: Review) {
  const row = holder(hr);
  await expect(
    hr.locator('tbody tr:has(input[type=radio]) th').first(),
  ).toHaveText('持卡人');
  const pass = row.getByRole('radio', { exact: true, name: '通过' });
  await expect(pass).toBeEnabled({ timeout: 20_000 });
  await row
    .getByRole('radio', {
      name: index === 6 ? '识别有误，已核实是本人' : '已核实是本人的卡',
    })
    .check();
  await pass.click();
  const modal = hr.getByRole('dialog').filter({ hasText: '仍然通过' }).last();
  const yes = button(hr, '仍然通过');
  await expect(yes).toBeDisabled();
  const reason = modal.locator('input.ant-input');
  await reason.fill('   ');
  await expect(yes).toBeDisabled();
  if (index === 6) return button(hr, '返回').click();
  await reason.fill('已当面请本人核实卡面未印姓名的工资卡为本人所有');
  await yes.click();
}

// 本人卡未印姓名可以当面核实，确认他人卡只能退回。
async function sendBack(hr: Page) {
  const row = holder(hr);
  await row.getByRole('radio', { name: '是别人的卡' }).check();
  await expect(
    row.getByRole('radio', { exact: true, name: '通过' }),
  ).toBeDisabled();
  await expect(
    row.getByRole('radio', { exact: true, name: '退回' }),
  ).toBeChecked();
  await row
    .locator('input.ant-input')
    .fill('卡上不是本人，请更换本人银行卡照片');
  await button(hr, '退回本人补交 1 项').click();
  await button(hr, '确定退回').click();
  await expect(
    hr.locator('tr[rowid]').filter({ hasText: sample(6).name }),
  ).toContainText('补交');
}

// 同一申请只换图，填报的卡号不动，等待银行、卡号、持卡人三项重新比对。
async function replaceCard({ index, person, recognize }: Review) {
  await person.reload();
  await expect(person.getByText(/卡上不是本人/).first()).toBeVisible();
  const row = person.locator('tr[data-entry="BANK_CARD"]');
  const buffer = await syntheticOriginal(
    person,
    sample(index),
    'BANK_CARD_REPLACE',
  );
  await row
    .locator('input[type=file]')
    .setInputFiles({ buffer, mimeType: 'image/png', name: 'corrected.png' });
  await expect(row.getByText('重新拍')).toBeVisible();
  await recognize(3);
  await expect(row).toContainText('持卡人 · 一致', { timeout: 20_000 });
  await person.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  await button(person, '提交补交内容').click();
  await button(person, '确定提交').click();
  await expect(person.getByText('HR 正在核对你的资料')).toBeVisible();
}

// 真实打开重交的照片，旧版本的结论不得沿用。
async function recheck(ctx: Review) {
  await sendBack(ctx.hr);
  await replaceCard(ctx);
  const fresh = await ctx.hr.context().browser()?.newPage();
  if (!fresh) throw new Error('缺少独立的经办窗口');
  try {
    await ctx.openReview(fresh, ctx.index);
    await expect(holder(fresh).locator('.os-status')).toHaveText('一致');
    await expect(fresh.locator('tr input[type=radio]:checked')).toHaveCount(0);
    await holder(fresh)
      .getByRole('radio', { name: '已核实是本人的卡' })
      .check();
    await submitReview(fresh);
  } finally {
    await fresh.close();
  }
}

// 必须由经办逐项核实后送独立审批。
async function submitReview(page: Page) {
  await page.getByRole('radio', { exact: true, name: '没有过期' }).check();
  const checks = page.getByRole('radio', { exact: true, name: '通过' });
  await expect(checks).toHaveCount(10);
  for (const check of await checks.all())
    if (!(await check.isChecked())) await check.check();
  for (const note of await page
    .locator('tr:has(input[value=pass]) input.ant-input')
    .all()) {
    if (!(await note.inputValue()))
      await note.fill('合成样本已当面核对原件及填写资料');
  }
  await button(page, '保存核验结果').click();
  await expect(button(page, '核验通过，提交审批')).toBeEnabled({
    timeout: 35_000,
  });
  await button(page, '核验通过，提交审批').click();
  await button(page, '确定提交').click();
  await expect(button(page, '撤回审批')).toBeVisible({ timeout: 20_000 });
}

// 独立审批人只见核验结论，失败断言不回显原件、号码或薪资。
async function masked(page: Page, index: number) {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  const data = sample(index);
  await page.getByPlaceholder('请输入姓名或工号').fill(data.name);
  await button(page, '搜索').click();
  await expect(button(page, '处理')).toHaveCount(1);
  await button(page, '处理').click();
  await expect(button(page, '同意')).toBeEnabled();
  const text = await page.locator('body').innerText();
  expect(/银行卡\s*已核验/.test(text)).toBe(true);
  const sensitive = [
    data.number,
    data.bank,
    '已当面请本人核实',
    '合成样本已当面核对',
    '卡上不是本人',
    '持卡人',
    '卡上没有印姓名',
  ];
  expect(sensitive.some((value) => text.includes(value))).toBe(false);
}

// 两张单分别跑换图与不换图分支，不复用办理人的会话。
export async function holderReview(ctx: Review) {
  await manual(ctx);
  await (ctx.index === 6 ? recheck(ctx) : submitReview(ctx.hr));
  const reviewer = await ctx.hr.context().browser()?.newPage();
  if (!reviewer) throw new Error('缺少独立审批窗口');
  try {
    await masked(reviewer, ctx.index);
  } finally {
    await reviewer.close();
  }
}
