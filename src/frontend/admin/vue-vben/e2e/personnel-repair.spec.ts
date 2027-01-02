// 事项 56 按单独场景选择，用真实登录、单据、照片回执和页面结果校验。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  applicant,
  button,
  choose,
  desktop,
  login,
  openPage,
} from './personnel/browser';
import { exitRow } from './personnel/exit';
import { reveal } from './personnel/masked';
import { stopChange } from './personnel/moves';
import { sample, syntheticOriginal } from './personnel/ocr';
import { fresh } from './personnel/retest';

desktop();
test.skip(process.env.PER_REPAIR !== '1', '只在本轮独立合成库选择相应阶段执行');

// 先查姓名再开唯一待办。日期或相同岗位碰巧一致时不能开错人。
async function searchApproval(
  page: Page,
  name: string,
  role = 'independent_checker',
) {
  await login(page, role);
  await openPage(page, 'workbench/pending');
  await page.getByPlaceholder('请输入姓名或工号').fill(name);
  await button(page, '搜索').click();
  const row = page.locator('tr.vxe-body--row').filter({ hasText: name });
  await expect(row).toHaveCount(1);
  await expect(row.getByText(name, { exact: true }).first()).toBeVisible();
  const id = await row.getAttribute('rowid');
  await page
    .locator(`tr[rowid="${id}"]`)
    .getByRole('button', { name: /处\s*理/ })
    .last()
    .click();
  await expect(page.getByText('处理单据').first()).toBeVisible();
}

// 免占原因与普通申请理由须分别准备，避免将普通理由误认成依据。
for (const [code, name, reason] of [
  ['P27', '合成新同事', '按人次独立计费的劳务，不占门店编制'],
  ['P41', '合成用工员', '临时劳务合同经批准免占编制'],
] as const) {
  test(`${code} 独立审批可核对免占依据`, async ({ page }) => {
    await searchApproval(page, name);
    await expect(page.getByText(reason, { exact: true }).first()).toBeVisible();
    if (code === 'P41')
      await expect(
        page.getByText('双方确认按新合同办理', { exact: true }).first(),
      ).toBeVisible();
  });
}

// 再现重新挂载的姓名表单无法切到证件号码。保留原证号不写入。
test('P43 获权姓名更正切证件再切回', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成更名员').click();
  await button(page, '修改姓名或证件').click();
  const dialog = page.getByRole('dialog').last();
  await dialog.getByRole('tab', { name: '证件号码' }).click();
  await expect(dialog.locator('input.ant-input').first()).toBeEditable();
  await expect(dialog.locator('.ant-picker-input input').first()).toBeVisible();
  await dialog.getByRole('tab', { name: '姓名' }).click();
  await expect(dialog.locator('input.ant-input').first()).toBeEditable();
  await expect(dialog.locator('.ant-picker-input input')).toHaveCount(0);
});

// 以本轮虚构员工姓名画卡，不能用真卡或人为提供核对结论。
async function requestCard(page: Page, name: string) {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, name).first().click();
  await button(page, '修改银行卡').click();
  const dialog = page.getByRole('dialog').last();
  const card = { ...sample(8), bank: '合成新银行', name };
  const inputs = dialog.locator('input.ant-input');
  await expect(inputs).toHaveCount(3);
  await inputs.nth(0).fill(card.number);
  await inputs.nth(1).fill(card.bank);
  await inputs.last().fill('合成员工当面申请更换工资卡');
  const buffer = await syntheticOriginal(page, card, 'BANK_CARD');
  await dialog
    .locator('input[type=file]')
    .setInputFiles({ buffer, mimeType: 'image/png', name: 'sample.png' });
  await expect(dialog.getByText('已上传')).toBeVisible();
  await button(page, '提交核对').click();
  await expect(dialog.getByRole('status')).toContainText('核对通过前仍用原卡');
}

// 双雇主在本轮先通过实际合并取得，两个标签页都必须回读。
const dualCard = process.env.PER_ROUND === 'both-card';
const cardOwner = dualCard ? '合成归档乙' : '合成异动员';

// 换卡前后核对精确旧号与目标号，只对布尔值断言。
async function cardInUse(page: Page, changed: boolean, original?: string) {
  await page.reload();
  await button(page, cardOwner).first().click();
  const drawer = page.getByRole('dialog').last();
  let old = original;
  for (const company of dualCard
    ? ['合成甲公司', '合成乙公司']
    : ['合成甲公司']) {
    // 切换公司后会重新遮住，每家都要点一次「查看」。
    if (dualCard) await page.getByRole('tab', { name: company }).click();
    await expect(drawer).toContainText(company);
    const value = await reveal(drawer, '银行卡号');
    old ??= value;
    expect(/^\d{12,19}$/.test(old) && old !== sample(8).number).toBe(true);
    expect(value === (changed ? sample(8).number : old)).toBe(true);
    const text = await drawer.innerText();
    expect(text.includes('合成新银行')).toBe(changed);
  }
  return old;
}

// 二店接收人无一店姓名及换卡权限，禁止利用待办条件探知申请人。
async function noCardName(page: Page) {
  await login(page, 'reviewer_receiver');
  await openPage(page, 'workbench/pending');
  const input = page.getByPlaceholder('请输入姓名或工号');
  await expect(input).toBeVisible();
  for (const q of ['', cardOwner]) {
    await input.fill(q);
    await button(page, '搜索').click();
    await page.waitForLoadState('networkidle');
    await expect(page.getByText(/暂时无法|读取失败/)).toHaveCount(0);
    await expect(
      page
        .locator('tr[rowid]')
        .filter({ hasText: /核对银行卡|合成异动员|合成归档乙/ }),
    ).toHaveCount(0);
    await expect(page.locator('canvas:visible')).toHaveCount(0);
  }
}

// 有完整字段权限且未填姓名的对照，只有唯一换卡单时才允许进入。
async function unfilteredCard(page: Page) {
  await login(page, 'reviewer_second');
  await openPage(page, 'workbench/pending');
  await expect(page.getByPlaceholder('请输入姓名或工号')).toBeEmpty();
  const row = page.getByRole('row').filter({ hasText: /核对银行卡|工资卡/ });
  await expect(row).toHaveCount(1);
  await row.getByRole('button', { name: /处\s*理/ }).click();
  await expect(page.getByText(cardOwner, { exact: true }).last()).toBeVisible();
}

// 独立人实际核图后决定。查看原件前和未确认持卡人时都不能核准。
async function reviewCard(page: Page, pass: boolean) {
  await (process.env.PER_ROUND === 'plain-card'
    ? unfilteredCard(page)
    : searchApproval(page, cardOwner, 'reviewer_second'));
  await expect(
    page.getByText('合成新银行', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.locator('canvas:visible')).toHaveCount(1);
  const confirm = button(page, '确定').last();
  await expect(confirm).toBeDisabled();
  if (pass) {
    await page
      .getByRole('checkbox', { name: '已核实是员工本人的银行卡' })
      .check();
    const note = page.locator('textarea:visible');
    if (await note.count())
      await note.last().fill('已当面核对本人银行卡和持卡人');
    await confirm.click();
    await page.locator('.ant-popover:visible .ant-btn-primary').last().click();
  } else {
    await button(page, '退回').click();
    await page.locator('textarea:visible').last().fill('请重新核实银行卡原件');
    await button(page, '退回给经办人').last().click();
  }
  await expect(
    page.locator('tr[rowid]').filter({ hasText: cardOwner }),
  ).toHaveCount(0);
  await expect(
    page.locator('tr[rowid]').filter({ hasText: '核对银行卡' }),
  ).toHaveCount(0);
}

// 同一在职档单店、双店分别建库。核对动作由另一人登录。
for (const code of ['P66', 'P84']) {
  for (const decision of ['核准', '退回']) {
    test(`${code} 经办从详情发起换卡后独立${decision}`, async ({
      browser,
      page,
    }) => {
      await requestCard(page, cardOwner);
      const old = await cardInUse(page, false);
      if (process.env.PER_ROUND === 'plain-card' || dualCard)
        await fresh(page, noCardName);
      const checker = await browser.newPage();
      try {
        await reviewCard(checker, decision === '核准');
      } finally {
        await checker.close();
      }
      await cardInUse(page, decision === '核准', old);
    });
  }
}

// 用鼠标完成操作。键盘提交不能证明上层弹窗拦截已消除。
test('P76 本人点选有误并提交', async ({ page }) => {
  await login(page, await applicant());
  const modal = page.locator('.ant-modal:visible');
  await modal.locator('.ant-select-selector').click();
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '手机号' })
    .click();
  await modal.locator('.ant-modal-title').click();
  await button(page, '有误').last().click();
  await expect(modal).toHaveCount(1);
  const submit = button(page, '提交有误说明');
  await modal.locator('textarea').fill('   ');
  await expect(submit).toBeDisabled();
  await modal.locator('textarea').fill('本人手机号末位需核实');
  await submit.click();
  await expect(
    page.getByText(/已提出异议，等待 HR 核实/).first(),
  ).toBeVisible();
});

// 按本人当日业务日期存稿，确认刷新后确有一张可删的未发单。
async function saveDraft(page: Page) {
  await login(page);
  await openPage(page, 'personnel');
  // 花名册日期由账套读回后才填上，先等到完整日期再取。
  const shown = page.locator('.ant-picker-input input:visible').first();
  await expect(shown).toHaveValue(/^\d{4}-\d{2}-\d{2}$/);
  const today = await shown.inputValue();
  await openPage(page, 'personnel/entry');
  await button(page, '发起入职').click();
  await page.locator('#entry-name').fill('合成清除员');
  await page.locator('#entry-login').fill('draft_synthetic');
  await choose(page, 'company', '合成甲公司');
  await page.locator('#entry-start').click();
  await page
    .locator(`.ant-picker-cell[title="${today}"]:visible`)
    .first()
    .click();
  await choose(page, 'store');
  const saved = page.waitForResponse(
    (r) =>
      r.url().endsWith('/drafts/entry/create') &&
      r.request().method() === 'POST',
  );
  await button(page, '保存草稿').click();
  const savedResponse = await saved;
  expect(savedResponse.status()).toBe(200);
  await page.reload();
}

// 删除后等待列表回读，不能把刷新中的空白页判为删除成功。
test('P87 未发起原单删除并刷新回查', async ({ page }) => {
  await saveDraft(page);
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成清除员' });
  await expect(row).toContainText('待发起');
  await row.getByRole('button', { name: /删\s*除/ }).click();
  await expect(
    page.getByText('草稿还没有发给员工，删除后不能恢复。'),
  ).toBeVisible();
  const removed = page.waitForResponse((r) => r.url().endsWith('/drafts/void'));
  await button(page, '确定').last().click();
  const removedResponse = await removed;
  expect(removedResponse.status()).toBe(200);
  await expect(row).toHaveCount(0);
  const read = page.waitForResponse((r) => r.url().endsWith('/entries/list'));
  await page.reload();
  const readResponse = await read;
  expect(readResponse.status()).toBe(200);
  await expect(button(page, '发起入职')).toBeVisible();
  await expect(row).toHaveCount(0);
});

// 已取消且查无其他同名原单。本次回读取原单详情，撤回或重开后的在职资料不能替代。
async function cancelled(page: Page) {
  await login(page);
  await openPage(page, 'personnel/entry');
  await page.locator('input.ant-input').first().fill('合成报到员');
  await button(page, '搜索').click();
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成报到员' })
    .filter({ hasText: '已取消' });
  await expect(row).toHaveCount(1);
  await row.getByRole('button', { name: /^查\s*看$/ }).click();
  const detail = page.getByRole('region', { exact: true, name: '入职单' });
  await expect(detail).toContainText('已取消');
  return detail;
}

// 第 30 天实际开图并取得回执，不能只看见按钮就认定仍有原件。
test('P81 第30日按原单查看证卡', async ({ page }) => {
  const drawer = await cancelled(page);
  // 每类只有一份，按钮只写类别，不带序号。
  for (const label of ['身份证两面', '银行卡照片']) {
    await expect(
      drawer.getByRole('button', { name: new RegExp(label) }),
    ).toHaveCount(1);
    const shown = page.waitForResponse((r) =>
      r.url().endsWith('/material/shown'),
    );
    await drawer.getByRole('button', { exact: true, name: label }).click();
    await expect(page.locator('canvas:visible')).toHaveCount(1);
    const shownResponse = await shown;
    expect(shownResponse.status()).toBe(200);
    await page.keyboard.press('Escape');
  }
});

// 原件、号码和清除状态均从原单核对，避免将空白页判为已清除。
test('P81 第31日原单逐字段显示清除', async ({ page }) => {
  const drawer = await cancelled(page);
  for (const title of ['证件号码', '银行卡号', '证件照片', '银行卡照片']) {
    await expect(
      drawer.getByText(new RegExp(`${title} · 已清除 \\d{4}-\\d{2}-\\d{2}`)),
    ).toBeVisible();
  }
  await expect(
    drawer.getByRole('button', { name: /身份证人像面|身份证两面|银行卡照片/ }),
  ).toHaveCount(0);
  await expect(
    drawer.locator('dt').filter({ hasText: /证件号码|银行卡号/ }),
  ).toHaveCount(0);
});

// 待生效原单已锁，第二人不能直接执行调薪，但可以确认第一人提出的取消。
test('P118 锁期内两人依次取消待生效调薪', async ({ browser, page }) => {
  const row = { kind: '调薪', person: '取消', proof: '6300.00' };
  await stopChange(page, row, '提出取消');
  const second = await browser.newPage();
  try {
    await stopChange(second, row, '确认取消');
    await page.reload();
    const result = page
      .locator('tr.vxe-body--row')
      .filter({ hasText: '合成取消员' })
      .filter({ hasText: '调薪' });
    await expect(result).toContainText('已取消');
    await expect(result.getByRole('button', { name: '确认生效' })).toHaveCount(
      0,
    );
  } finally {
    await second.close();
  }
});

// 目录管理员不靠员工资料权限查询，在待到岗当日停用一店只可看影响。
test('P73 组织预览列出待到岗影响', async ({ page }) => {
  await login(page, 'operator');
  await openPage(page, 'opm/org_unit');
  await page.getByTestId('org-node-4001').first().click();
  await page.getByRole('button', { name: /更多操作/ }).click();
  await page.getByText('停用', { exact: true }).last().click();
  await page.getByTestId('intent-reason').fill('一店申请停用，核对待到岗原单');
  await page.getByTestId('intent-preview').click();
  const issues = page.getByTestId('intent-blocked');
  // 名单里可能还有别的在办单，入职单要写明种类和计划日期。
  await expect(
    issues
      .locator('li')
      .filter({ hasText: /入职单 \d+ · 计划日期 \d{4}-\d{2}-\d{2}/ })
      .first(),
  ).toBeVisible();
  await expect(page.getByTestId('intent-confirm')).toHaveCount(0);
  await expect(issues).not.toContainText('合成报到员');
});

// 退回转正后原办理人离职，另一个具备转正接手资格的经办人才能选择合格候选。
test('P94 退回后由合格经办接手', async ({ page }) => {
  await login(page, 'reviewer_second');
  await openPage(page, 'personnel/move');
  const record = page
    .locator('tr[rowid]')
    .filter({ hasText: '合成转正员' })
    .filter({ hasText: '待提交' })
    .first();
  await expect(record).toBeVisible();
  const id = await record.getAttribute('rowid');
  const row = page.locator(`tr[rowid="${id}"]`);
  await row
    .getByRole('button', { name: /接\s*手/ })
    .last()
    .click();
  const dialog = page.getByRole('dialog').last();
  await dialog.locator('.ant-select-selector').click();
  const candidate = page.locator('.ant-select-item-option:visible');
  await expect(candidate).toHaveCount(1);
  await expect(candidate).toContainText(/合成复审人.*一店/);
  await candidate.click();
  await dialog.getByRole('button', { name: /接\s*手/ }).click();
  const reason = page.getByRole('dialog').last();
  await reason.locator('textarea').fill('原经办已离任，按原考核材料继续核实');
  await reason.getByRole('button', { name: /接\s*手/ }).click();
  // 当前处理完毕后表格会重新分配行号，按同一人与事项回查修改入口。
  await expect(reason).toHaveCount(0);
  await page.reload();
  const current = page
    .locator('tr[rowid]')
    .filter({ hasText: '合成转正员' })
    .filter({ hasText: '待提交' })
    .first();
  await expect(current).toContainText('转正');
  const currentId = await current.getAttribute('rowid');
  await expect(
    page
      .locator(`tr[rowid="${currentId}"]`)
      .getByRole('button', { name: /修\s*改/ })
      .last(),
  ).toBeVisible();
});

// 实际填写工资结清，核对单列字段在桌面窗口可读。更正须在原记录上另加一条。
test('P14 P72 工资交接完成后另加更正', async ({ page }) => {
  const record = await exitRow(page, '合成离职员');
  await record.getByRole('button', { name: '更新交接' }).click();
  const items = page
    .locator('tr')
    .filter({ has: page.getByText('工资结清', { exact: true }) });
  await items.getByRole('button', { name: '更新交接' }).click();
  const modal = page.getByRole('dialog').last();
  const proof = modal.locator('input.ant-input').last();
  await expect(proof).toBeVisible();
  const box = await proof.boundingBox();
  expect(box?.width).toBeGreaterThan(240);
  await proof.fill('已核对合成结清记录');
  await button(page, '保存').last().click();
  await expect(items).toContainText('已完成');
  await expect(items.getByRole('button', { name: '更新交接' })).toHaveCount(0);
  await correctSettlement(page);
  await expect(items).toHaveCount(2);
  await expect(items.filter({ hasText: '原记录' })).toContainText(
    '已核对合成结清记录',
  );
  await expect(items.filter({ hasText: '更正记录' })).toContainText(
    '补记结清凭据',
  );
});

// 系统分派时按表单补差异，人工转办只交核实说明。
async function correctSettlement(page: Page) {
  const source = page
    .locator('tr')
    .filter({ has: page.getByText('工资结清', { exact: true }) });
  await source.getByRole('button', { name: '更正交接' }).click();
  const fields = page.getByRole('dialog').last().locator('input.ant-input');
  await expect(fields.last()).toBeVisible();
  if ((await fields.count()) === 2)
    await fields.first().fill('已核实结清日期有变化');
  await fields.last().fill('补记结清凭据');
  await button(page, '保存').last().click();
}

// 由原单当日判断暂缓，不用异步清理行数推测。
test('P82 到期未结清时原离职单展示暂缓依据', async ({ page }) => {
  const record = await exitRow(page, '合成离职员');
  // 七项系统核查加发单时填的“归还工作服”，一项都没办。写“还没核对”，不能写成已结清，也不能照常给预计清除日。
  await expect(record.getByText(/^暂缓清除/)).toHaveText(
    /^暂缓清除\s+还没核对$/,
  );
  await expect(record).toContainText(/0\s*\/\s*8/);
  await expect(record).not.toContainText('预计清除日');
});

// 同一待到岗员工关联的岗位走独立保存请求，受阻后保留表单并提示影响。
test('P73 岗位停用列出待到岗影响并保留编辑', async ({ page }) => {
  await login(page, 'operator');
  await openPage(page, 'opm/position');
  // 同名岗位按编码与固定列行标识去重，不能停用同名的另一家公司岗位。
  const post = page
    .locator('tr[rowid]:visible')
    .filter({ hasText: '合成店员' })
    .filter({ hasText: /\bpost1\b/ });
  await expect(post.first()).toBeVisible();
  const ids = await post.evaluateAll((rows) =>
    rows.map((row) => row.getAttribute('rowid')),
  );
  expect(new Set(ids).size).toBe(1);
  await page
    .locator(`tr[rowid="${ids[0]}"]`)
    .getByTestId('edit')
    .last()
    .click();
  await page
    .getByTestId('field-status')
    .locator('.ant-select-selector')
    .click();
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '停用' })
    .click();
  const saved = page.waitForResponse(
    (r) => r.request().method() === 'PUT' && /\/positions\/\d+$/.test(r.url()),
  );
  await button(page, '保存').last().click();
  const result = await saved;
  expect(result.status()).toBe(409);
  const message = page.getByTestId('save-error').last();
  await expect(message).toContainText(/待到岗|入职/);
  await expect(message).toContainText(/\d{4}-\d{2}-\d{2}/);
  await expect(message).not.toContainText('合成报到员');
  await expect(page.getByTestId('field-status')).toContainText('停用');
});
