// 提前报到、实际与计划改期、独立处置及重开原单。每条路径从空库单独启动。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { button, login, openPage } from './personnel/browser';
import { approve, pending } from './personnel/lifecycle';
import { choose, detail, shift, submitChange } from './personnel/moves';
import {
  day,
  entry,
  fresh,
  inspect,
  pick,
  round,
  sendBack,
  sign,
  signal,
} from './personnel/retest';

const mode = round();
const worker = '合成改期员';
const locked = '合成终止员';

// 实际日和查验依据均从页面录入，不能直接把申请当作已报到。
async function report(page: Page, name: string) {
  await inspect(page, name);
  await pick(page, await day());
  await page
    .locator('[role=dialog]:visible input.ant-input:visible')
    .first()
    .fill('99');
  await page.getByRole('checkbox', { name: /本人、证件/ }).check();
  await button(page, '提出改日期').click();
}

// 必须看到核查结果，再按服务器要求核对原件。
async function reschedule(page: Page) {
  await expect(
    page
      .getByText(
        mode === 'reduce' ? '申请改入职日期' : '日期有变化，需要重新审批',
      )
      .first(),
  ).toBeVisible();
  await page
    .locator('textarea:visible')
    .first()
    .fill('门店和本人已核对实际到店日期');
  const preview = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-reschedule/preview'),
  );
  await button(page, '核对新日期').click();
  const reply = await preview;
  expect(reply.status()).toBe(200);
  const previewBody = await reply.json();
  if (previewBody.action === 'CHECK_EXPIRY') {
    await page.getByRole('button', { name: /身份.*面/ }).click();
    await expect(button(page, '放大')).toBeVisible();
    await page.keyboard.press('Escape');
    await page.locator('textarea:visible').last().fill('证件在到店日有效');
    await button(page, '新日期仍有效').click();
  }
  // 列表标签也写“审批中”，须以提交返回成功为准，再做后面的改动。
  const sent = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-reschedule/submit'),
  );
  await button(page, '提交重新审批').click();
  const result = await sent;
  expect(result.status()).toBe(200);
  await expect(page.getByText('审批中', { exact: true }).last()).toBeVisible();
}

// 经办人从我发起的撤回本人改期，固定列按同行身份匹配。
async function withdraw(page: Page) {
  await login(page);
  await openPage(page, 'workbench/mine');
  const row = page
    .locator('tr[rowid]')
    .filter({ hasText: worker })
    .filter({ hasText: '改入职日期' });
  await expect(row.first()).toBeVisible();
  const id = await row.first().getAttribute('rowid');
  await page
    .locator(`tr[rowid="${id}"]`)
    .getByRole('button', { name: /撤\s*回/ })
    .last()
    .click();
  const action = page
    .locator('footer:visible')
    .getByRole('button', { name: /撤\s*回/ })
    .last();
  if (await action.isVisible()) await action.click();
  const modal = page.locator('.ant-modal:visible,.ant-popover:visible').last();
  await expect(modal).toBeVisible();
  const reason = modal.locator('textarea:visible');
  if (await reason.count()) await reason.fill('门店补录到岗说明，暂撤回改期');
  await modal.locator('.ant-btn-primary').last().click();
  await expect(modal).toHaveCount(0);
}

// 原单退回后保留报到事实，不得将原先的签名继续作为亲验。
async function reject(page: Page) {
  await pending(page, worker);
  await button(page, '退回').click();
  await page.locator('textarea:visible').fill('重新核实到岗日期和证明');
  await sendBack(page);
}

// 不点重试或刷新绕过第一次读到的失效状态。
for (const outcome of ['returned', 'withdrawn', 'actual']) {
  test(`R2 P30 P107 已报到按实改期 ${outcome}`, async ({ page }) => {
    test.skip(mode !== outcome);
    await report(page, worker);
    await reschedule(page);
    if (outcome === 'actual') {
      await fresh(page, async (p) => {
        await pending(p, worker);
        await approve(p, worker, '30-批准');
      });
      await openPage(page, 'personnel');
      await expect(button(page, worker)).toHaveCount(1);
      return;
    }
    await fresh(page, outcome === 'returned' ? reject : withdraw);
    await fresh(page, async (p) => {
      await inspect(p, worker);
      await expect(button(p, '未入职')).toHaveCount(0);
      await expect(button(p, '提出改日期')).toBeVisible();
    });
  });
}

// 沿用分支脚本已经批准的次日再顺延一天的新计划。
test('R2 P39 新日重新查验到岗', async ({ page }) => {
  test.skip(mode !== 'plan');
  await signal('later');
  await inspect(page, worker, 'reviewer_arrival');
  await expect(
    page.locator('[role=dialog]:visible .ant-picker input').first(),
  ).toHaveValue(await day(2));
  await sign(page);
  await button(page, '已到岗').click();
  await expect(page.getByRole('heading', { name: '已入职' })).toBeVisible();
  await button(page, '返回').click();
  await openPage(page, 'personnel');
  await expect(button(page, worker)).toBeVisible();
});

// 复用独立处置人真实终止结果，撤销同一把锁后再开，必须有两张不同进度的单。
test('R2 P48 P58 P123 解锁重开保留原单', async ({ page }) => {
  test.skip(mode !== 'reopen');
  await signal('unlock');
  const rows = await entry(page, locked);
  await expect(rows).toContainText('已取消');
  await rows.getByRole('button', { name: '按原内容重新填写' }).click();
  await button(page, '确定').last().click();
  await expect(rows).toHaveCount(2);
  await page.reload();
  await expect(rows.filter({ hasText: '已取消' })).toHaveCount(1);
  await expect(rows.filter({ hasText: /待核验|待填写|待补交/ })).toHaveCount(1);
});

// 实际日与计划日都未锁，独立处理人须看到中间日受阻。
test('R2 P121 P122 仅中间日锁定', async ({ page }) => {
  test.skip(mode !== 'middle');
  await signal('middle');
  await report(page, locked);
  await expect(page.getByText(/锁定|已锁/).first()).toBeVisible();
  await expect(button(page, '提交重新审批')).toHaveCount(0);
  await fresh(page, async (p) => {
    await login(p, 'reviewer_resolver');
    await openPage(p, 'workbench/pending');
    await p.getByText('卡住的单据', { exact: false }).first().click();
    await p.getByPlaceholder('请输入姓名或工号').fill(locked);
    await button(p, '搜索').click();
    await expect(p.getByText(locked, { exact: true }).first()).toBeVisible();
    await button(p, '处理').click();
    await expect(p.getByText(/中间|期间|区间|改期.*锁/).first()).toBeVisible();
    await expect(p.getByText('实际到岗日被锁')).toHaveCount(0);
  });
});

// 门店提早一天，送审后才调减名额，必须明确列出缺额日期。
test('R2 P27 P39 送审后缩编提示缺额日', async ({ page }) => {
  test.skip(mode !== 'reduce');
  const row = await entry(page, locked, 'reviewer_store');
  await row.getByRole('button', { name: '申请改入职日期' }).click();
  // 弹窗出来后再填，否则会填到列表上的筛选日期。
  await expect(page.getByRole('dialog').getByText('新入职日期')).toBeVisible();
  await pick(page, await day(1));
  await reschedule(page);
  await signal('reduce');
  await fresh(page, async (p) => {
    await pending(p, locked);
    const reply = p.waitForResponse((r) =>
      r.url().endsWith('/approvals/preview'),
    );
    // 名额不够时只核对，不能继续发出批准。
    const approved: string[] = [];
    p.on('request', (r) => {
      if (r.url().endsWith('/approvals/change')) approved.push(r.url());
    });
    await button(p, '同意').click();
    await p.locator('.ant-popover:visible .ant-btn-primary').click();
    const receipt = await reply;
    expect(receipt.status()).toBe(409);
    const message = p
      .locator(
        '[role=alert]:visible,.ant-message-notice:visible,.ant-notification-notice:visible',
      )
      .filter({ hasText: /编制|名额/ });
    await expect(message.first()).toContainText(await day(1));
    await expect(
      p.locator('.ant-popover:visible .ant-btn-primary'),
    ).toHaveCount(0);
    expect(approved).toHaveLength(0);
  });
});

// 对照用工类型与两种不同原因，禁止用申请说明代替免占依据。
test('R2 P41 全职转劳务分别注明理由', async ({ page }) => {
  test.skip(mode !== 'labor');
  await login(page);
  const today = await detail(page, '用工');
  await expect(page.getByRole('dialog').last()).toContainText('全职');
  await button(page, '办理异动').click();
  await page.getByRole('radio', { exact: true, name: '变更用工类型' }).check();
  await pick(page, shift(today, 1));
  await choose(page, '变更后', '劳务');
  await choose(page, '工资组', '合成月薪组');
  await page.locator('textarea:visible').last().fill('双方确认按新合同办理');
  await page.getByRole('radio', { exact: true, name: '否' }).check();
  await page
    .locator('textarea:visible')
    .first()
    .fill('临时劳务合同经批准免占编制');
  await submitChange(page, {
    kind: '变更用工类型',
    person: '用工',
    proof: '劳务',
  });
});

// 审批、执行由不同角色完成，再由经办核对次日实际用工类型。
test('R2 P41 次日转劳务详情', async ({ page }) => {
  test.skip(mode !== 'labor');
  await login(page);
  const date = await detail(page, '用工');
  expect(date).toBe(await day(1));
  const box = page.getByRole('dialog').last();
  await expect(box).toContainText('劳务');
  await expect(box).toContainText('合成月薪组');
});
