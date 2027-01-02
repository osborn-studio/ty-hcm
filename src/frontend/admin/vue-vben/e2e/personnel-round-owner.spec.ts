// 接手人、指派人与门店分开登录。上传证明全部在内存中生成。
import type { Page } from '@playwright/test';

import { Buffer } from 'node:buffer';

import { expect, test } from '@playwright/test';

import { documentNumber, syntheticImage } from './personnel/applicant';
import { button, login, openPage } from './personnel/browser';
import { exitRow } from './personnel/exit';
import { approve, pending } from './personnel/lifecycle';
import { actionOn, submitChange } from './personnel/moves';
import {
  entry,
  fresh,
  inspect,
  pick,
  round,
  sign,
  signal,
} from './personnel/retest';

const mode = round();
const employee = '合成报到员';

// 原负责人有效时不允许提前接管。先在门店提出资料异议。
async function dispute(page: Page) {
  await inspect(page, employee, 'reviewer_store');
  await page
    .locator('[role=dialog]:visible input.ant-input:visible')
    .first()
    .fill('31');
  await button(page, '对不上').click();
  await page.locator('textarea:visible').last().fill('姓名用字与原件需复核');
  const notified = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-arrival/objection'),
  );
  await button(page, '通知经办 HR').last().click();
  const response = await notified;
  expect(response.status()).toBe(200);
  await expect(page.getByText('已通知经办 HR 核实').first()).toBeVisible();
  await expect(
    page.getByRole('button', { disabled: false, name: '已到岗' }),
  ).toHaveCount(0);
}

// 只允许选择本轮具名的合成接手人，不接受同名候选中的第一行。
async function assign(page: Page, name: string) {
  const row = await entry(page, name, 'reviewer_lead');
  const act = row.getByRole('button', { name: /接\s*手/ });
  await act.click();
  const box = page.getByRole('dialog').last();
  await box.locator('.ant-select-selector').click();
  const choice = page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: /合成接手人.*一店/ });
  await expect(choice).toHaveCount(1);
  await choice.click();
  await box
    .locator('textarea,input.ant-input')
    .last()
    .fill('原经办离任，委派新经办继续办理');
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await box.locator('button.ant-btn-primary').last().click();
  const receipt = await changed;
  expect(receipt.status()).toBe(200);
  await expect(box).toHaveCount(0);
  await expect(act).toHaveCount(0);
}

// 接手后须由新经办完成核实，不可借原上级权限代办。
async function resolve(page: Page) {
  const row = await entry(page, employee, 'reviewer_next');
  const detail = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-arrival/detail'),
  );
  await row.getByRole('button', { name: '核实报到与锁定情况' }).click();
  const reply = await detail;
  expect(reply.status()).toBe(200);
  const { actions, facts, takeoverRequired } = await reply.json();
  expect(takeoverRequired).not.toBe(true);
  expect(actions).toContain('VERIFY_DATE');
  expect(facts?.some((f: { pending?: boolean }) => f.pending)).toBe(true);
  await button(page, '资料没有错').first().click();
  await page
    .locator('textarea:visible')
    .last()
    .fill('已核对本人证件，无需改动姓名');
  const verified = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-arrival/verify'),
  );
  await button(page, '资料没有错').last().click();
  const response = await verified;
  expect(response.status()).toBe(200);
  await expect(page.locator('textarea:visible')).toHaveCount(0);
}

// 不让一种状态失败吞掉另一份待核验或待填写样本。
test('R2 P46 P59 离任前门店报告异议并交接', async ({ page }) => {
  test.skip(mode !== 'handover');
  const row = await entry(page, employee, 'reviewer_lead');
  await expect(row.getByRole('button', { name: /接\s*手/ })).toHaveCount(0);
  await fresh(page, dispute);
  await signal('leave');
  await fresh(page, (p) => assign(p, employee));
  await fresh(page, resolve);
  await fresh(page, arrive);
});

// 与正向样本相同的离任和资料异议，唯一差别是指派权限不涵盖已审批状态。
test('R2 P46 P59 只有草稿接手权不能接手待到岗单', async ({ page }) => {
  test.skip(mode !== 'draft-only');
  await fresh(page, dispute);
  await signal('leave');
  const row = await entry(page, employee, 'reviewer_lead');
  await expect(row).toContainText(/待到岗|待核实/);
  await expect(row.getByRole('button', { name: /接\s*手/ })).toHaveCount(0);
  const draft = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成填报员' });
  await expect(draft.getByRole('button', { name: /接\s*手/ })).toBeEnabled();
  await page.reload();
  await expect(row).toContainText(/待到岗|待核实/);
  await expect(row.getByRole('button', { name: /接\s*手/ })).toHaveCount(0);
});

// 原经办离任不妨碍已核准且无异议的正常单由门店继续执行。
async function arrive(page: Page) {
  await inspect(page, employee, 'reviewer_store');
  const existing = mode === 'handover';
  if (existing) {
    await expect(
      page.locator('[role=dialog]:visible input.ant-input:visible'),
    ).toHaveCount(0);
    await page.getByRole('checkbox', { name: /本人、证件/ }).check();
  } else await sign(page);
  const endpoint = existing
    ? '/enterprise-personnel-arrival/inspect'
    : '/enterprise-personnel-arrival/report';
  const report = page.waitForResponse((r) => r.url().endsWith(endpoint));
  await button(page, '已到岗').click();
  const receipt = await report;
  expect(receipt.status()).toBe(200);
  await expect(page.getByRole('heading', { name: '已入职' })).toBeVisible();
}

test('R2 P59 原经办离任后正常单确认到岗', async ({ page }) => {
  test.skip(mode !== 'depart');
  await signal('leave');
  await arrive(page);
});

for (const name of ['合成填报员', '合成核验员']) {
  test(`R2 P46 交接后回读 ${name}`, async ({ page }) => {
    test.skip(mode !== 'depart');
    await assign(page, name);
    await fresh(page, async (p) => {
      const row = await entry(p, name, 'reviewer_next');
      await expect(row).toContainText(
        name === '合成核验员' ? '待核验' : '待填写',
      );
      await expect(
        row
          .getByRole('button', {
            name: name === '合成核验员' ? /核\s*验/ : /查\s*看/,
          })
          .first(),
      ).toBeEnabled();
    });
  });
}

// 旧档补号和生成新同名冲突用独立数据，控件按实际资料类型区分。
async function correction(page: Page, legacy: boolean) {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, legacy ? '合成归档甲' : '合成异动员')
    .first()
    .click();
  if (legacy) await expect(page.getByText('证件待补').first()).toBeVisible();
  await button(page, '修改姓名或证件').click();
  const box = page.getByRole('dialog').last();
  await box
    .locator('input.ant-input')
    .first()
    .fill(legacy ? documentNumber('339') : employee);
  if (legacy) {
    await pick(page, '2035-01-20');
    await box.getByRole('checkbox').check();
  }
  await box.locator('input.ant-input').last().fill('已核实本人合成证明');
  await attachment(page, '证明材料 1', 'PROOF');
  if (mode === 'proof-only') return;
  if (legacy) {
    await attachment(page, '身份证人像面 1', 'ID_FRONT');
    await attachment(page, '身份证国徽面 1', 'ID_BACK');
  }
  await button(page, '提交审批').click();
  await expect(box.getByRole('status')).toContainText('审批中');
}

// 按控件标签选择材料，不依赖文件框顺序或把证明当作身份证。
async function attachment(page: Page, title: string, slot: string) {
  const part = page
    .getByRole('dialog')
    .last()
    .locator('div.gap-3')
    .filter({ has: page.locator('input[type=file]') })
    .filter({ hasText: title });
  await expect(part).toHaveCount(1);
  const buffer = Buffer.from(await syntheticImage(page, slot), 'base64');
  await part
    .locator('input[type=file]')
    .setInputFiles({ buffer, mimeType: 'image/png', name: 'proof.png' });
  await expect(part.getByText('已上传')).toBeVisible();
}

// 编辑中和材料不全时，独立审批人仍能进入待办，且没有身份更正待审原单。
async function noReview(page: Page) {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  await expect(page.getByPlaceholder('请输入姓名或工号')).toBeVisible();
  await page.waitForLoadState('networkidle');
  await expect(page.getByText(/读取失败|加载失败|暂时无法/)).toHaveCount(0);
  await expect(
    page.locator('tr[rowid]').filter({ hasText: '姓名证件更正' }),
  ).toHaveCount(0);
}

test('R2 P45 仅证明缺身份证原件不送审', async ({ page }) => {
  test.skip(mode !== 'proof-only');
  await correction(page, true);
  await fresh(page, noReview);
  await button(page, '提交审批').click();
  const box = page.getByRole('dialog').last();
  await expect(box.getByRole('alert')).toContainText(/上传所需材料|证件原件/);
  await expect(box.getByText('审批中', { exact: true })).toHaveCount(0);
  await fresh(page, noReview);
});

// 提交后由独立人读取原件再同意，捕获原 409。
async function checkProof(page: Page) {
  await pending(page, '姓名证件更正');
  const shown = page.waitForResponse((r) =>
    r.url().endsWith('/original/shown'),
  );
  await button(page, '证明材料').click();
  await expect(page.locator('canvas:visible')).toHaveCount(1);
  const receipt = await shown;
  expect(receipt.status()).toBe(200);
  await page.keyboard.press('Escape');
  await approve(page, '姓名证件更正', '独立更正');
}

test('R2 P43 P45 旧档补号审批后原工作回读', async ({ page }) => {
  test.skip(mode !== 'legacy');
  await correction(page, true);
  await fresh(page, checkProof);
  await page.reload();
  await button(page, '合成归档甲').first().click();
  const box = page.getByRole('dialog').last();
  await expect(box).toContainText('ST00001');
  await expect(box).not.toContainText('证件待补');
  await expect
    .poll(async () => {
      const content = await box.innerText();
      return content.includes(documentNumber('339'));
    })
    .toBe(true);
});

test('R2 P61 批准后新同名要求核对', async ({ page }) => {
  test.skip(!['names', 'same-name'].includes(mode ?? ''));
  await correction(page, false);
  await fresh(page, checkProof);
  await fresh(page, async (p) => {
    await inspect(p, employee);
    await sign(p);
    await button(p, '已到岗').click();
    await expect
      .soft(p.getByText(/同名.*核对|核对.*同名/).first())
      .toBeVisible();
    await expect(p.getByRole('heading', { name: '已入职' })).toHaveCount(0);
  });
});

// 有重名时先核对提示和禁用状态，取消再回查原单，最后证明可明确识别的人能办理。
test('R2 P46 重名不允许误转', async ({ page }) => {
  test.skip(mode !== 'ambiguous');
  await signal('leave');
  const row = await entry(page, '合成核验员', 'reviewer_lead');
  await row.getByRole('button', { name: /接\s*手/ }).click();
  const box = page.getByRole('dialog').last();
  await box.locator('.ant-select-selector').click();
  const options = page.locator('.ant-select-item-option:visible');
  await expect(options.filter({ hasText: /合成接手人.*一店/ })).toHaveCount(1);
  await expect(
    page.getByText(/重名|同名.*无法|姓名重复/).first(),
  ).toBeVisible();
  await expect(
    options
      .filter({ hasText: '合成重名人' })
      .and(page.locator(':not(.ant-select-item-option-disabled)')),
  ).toHaveCount(0);
  await page.keyboard.press('Escape');
  await box.locator('textarea,input.ant-input').last().fill('未选择前不能误转');
  await expect(box.locator('button.ant-btn-primary').last()).toBeDisabled();
  await page.reload();
  await expect(row.getByRole('button', { name: /接\s*手/ })).toBeEnabled();
  await fresh(page, (p) => assign(p, '合成核验员'));
  await fresh(page, async (p) => {
    const target = await entry(p, '合成核验员', 'reviewer_next');
    await expect(
      target.getByRole('button', {
        name: /核\s*验/,
      }),
    ).toBeEnabled();
  });
});

// 只作用于已在浏览器真实退回的单据。
test('R2 P46 P94 原经办工作结束', async () => {
  test.skip(!['exit-owner', 'move-owner'].includes(mode ?? ''));
  await signal('depart');
});

test('R2 P94 接手转正原单重送', async ({ page }) => {
  test.skip(mode !== 'move-owner');
  const row = { kind: '转正', person: '转正', proof: '正式' };
  await login(page, 'reviewer_second');
  await openPage(page, 'personnel/move');
  await actionOn(page, row, '修改');
  const reason = page.locator('textarea:visible').last();
  await expect(reason).toHaveValue('经双方核实办理转正');
  await reason.fill('已核实试用期考评结果并与员工确认');
  await submitChange(page, row);
});

// 离职退回稿同样从新经办登录回读交接原文，不能只看操作成功提示。
test('R2 P46 离职接手原交接清单', async ({ page }) => {
  test.skip(mode !== 'exit-owner');
  const row = await exitRow(page, '合成异动员', 'reviewer_second');
  await expect(row).toContainText('待提交');
  await row.getByRole('button', { name: /接\s*手/ }).click();
  const box = page.getByRole('dialog').last();
  await box.locator('.ant-select-selector').click();
  const choice = page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: /合成复审人.*一店/ });
  await expect(choice).toHaveCount(1);
  await choice.click();
  await box.locator('textarea').fill('原经办离任，由本店复审人接手');
  await box.locator('button.ant-btn-primary').last().click();
  await expect(box).toHaveCount(0);
  await page.reload();
  await row.getByRole('button', { name: '继续填写' }).click();
  await expect(page.getByLabel('交接事项')).toHaveValue('归还工作服');
  await expect(page.getByLabel('说明', { exact: true })).toHaveValue(
    '与接收人约好归还时间',
  );
});

// 对照双项补交的第一次签名。明确跳过手机和卡号，只保存另外八项。
async function eight(page: Page) {
  await page.getByRole('radio', { exact: true, name: '没有过期' }).check();
  await page
    .getByRole('radio', { exact: true, name: '已核实是本人的卡' })
    .check();
  const rows = page.locator('tr:has(input[value="pass"])');
  await expect(rows).toHaveCount(10);
  for (const row of await rows
    .filter({
      hasNot: page.getByRole('rowheader', { name: /^(手机号|银行卡号)$/ }),
    })
    .all()) {
    await row.getByRole('radio', { exact: true, name: '通过' }).check();
    const note = row.locator('input.ant-input');
    if (await note.count()) await note.fill('已当面核对合成材料');
  }
  await expect(
    page.getByRole('radio', { checked: true, exact: true, name: '通过' }),
  ).toHaveCount(8);
  await button(page, '保存核验结果').click();
  await expect(rows).toHaveCount(2, { timeout: 30_000 });
}

// 手机和卡号填写不同原因，复用本人补交脚本核对原因和可改范围。
test('R2 P51 先核八项再退两项', async ({ page }) => {
  test.skip(mode !== 'resign');
  const row = await entry(page, '合成填报员');
  await row.getByRole('button', { name: /核\s*验/ }).click();
  await eight(page);
  for (const [field, reason] of [
    ['手机号', '请再核对手机号'],
    ['银行卡号', '卡号照片反光，请核实卡号'],
  ]) {
    const item = page
      .locator('tr:has(input[value="return"])')
      .filter({ has: page.getByText(field, { exact: true }) });
    await item.getByRole('radio', { name: '退回' }).check();
    await item.locator('input.ant-input').fill(reason);
  }
  await button(page, '退回本人补交 2 项').click();
  await button(page, '确定退回').click();
  await expect(row).toContainText('待补交');
});

// 先证实待核页加载了五个准确的字段，再断言未核完没有可用的送审按钮。
test('R2 P51 补交后只核关联项', async ({ page }) => {
  test.skip(mode !== 'resign');
  const row = await entry(page, '合成填报员');
  await row.getByRole('button', { name: /核\s*验/ }).click();
  const labels = page.locator('tr:has(input[value="pass"]) th[scope="row"]');
  await expect(labels).toHaveCount(5);
  for (const text of [
    '手机号',
    '开户银行',
    '银行卡号',
    '银行卡照片',
    '持卡人',
  ]) {
    await expect(
      labels.filter({ hasText: new RegExp(`^${text}$`) }),
    ).toHaveCount(1);
  }
  await expect(
    page.getByRole('button', { disabled: false, name: '核验通过，提交审批' }),
  ).toHaveCount(0);
  await expect(button(page, '撤回审批')).toHaveCount(0);
});

// 待办内双件逐一显示后再核实，误选同人时不得产生第二份档案。
async function compareNames(page: Page, same: boolean) {
  await pending(page, '同名核对');
  const pictures = page.locator('figure').filter({ hasText: '身份证' });
  await expect(pictures).toHaveCount(2);
  for (const item of await pictures.all()) {
    const canvas = item.locator('canvas');
    if (!(await canvas.isVisible()))
      await item.getByRole('button', { name: /查\s*看/ }).click();
    await expect(canvas).toBeVisible();
  }
  await expect(page.locator('figure canvas:visible')).toHaveCount(2);
  await page
    .getByRole('radio', {
      exact: true,
      name: same ? '是同一个人' : '不是同一个人',
    })
    .check();
  await page
    .locator('textarea:visible')
    .last()
    .fill(same ? '同一人，返回原档进一步核实' : '两份合成原件属于不同员工');
  await button(page, '确定').last().click();
  await page
    .locator(
      '.ant-popover:visible .ant-btn-primary,.ant-modal:visible .ant-btn-primary',
    )
    .last()
    .click();
  await expect(
    page.locator('tr[rowid]').filter({ hasText: '同名核对' }),
  ).toHaveCount(0);
}

// 原报到事实仍在时只亲验，不再次登记报到。
async function continueArrival(page: Page) {
  const row = await entry(page, employee);
  await row.getByRole('button', { name: '确认到岗' }).click();
  await expect(page.getByText('实际到岗日期')).toBeVisible();
  const field = page.locator('[role=dialog]:visible input.ant-input:visible');
  if ((await field.count()) && (await field.first().isEnabled()))
    await field.first().fill('31');
  const confirm = page.getByRole('checkbox', { name: /本人、证件/ });
  if (await confirm.count()) await confirm.check();
  await button(page, '已到岗').click();
  await expect(page.getByRole('heading', { name: '已入职' })).toBeVisible();
}

// 同名提示本身有误时仍独立检查处理结果，组结果保留首次失败。
test('R2 P61 双件判别后回读名册', async ({ page }) => {
  test.skip(!['names', 'same-name'].includes(mode ?? ''));
  const same = mode === 'same-name';
  await compareNames(page, same);
  if (!same) await fresh(page, continueArrival);
  await fresh(page, async (p) => {
    await login(p);
    await openPage(p, 'personnel');
    const rows = p.locator('tr.vxe-body--row').filter({ hasText: employee });
    await expect(rows).toHaveCount(same ? 1 : 2);
    await expect(rows.filter({ hasText: 'ST00002' })).toHaveCount(1);
  });
});
