// 甲乙两家合成雇主使用同一名已核人员，截止、恢复和再次入职均要求回到原账号查验。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import {
  absentMaterial,
  input,
  openForm,
  returningCard,
  returningProfile,
  upload,
} from './personnel/applicant';
import { button, login, openPage } from './personnel/browser';
import {
  approveChange,
  details,
  exitRow,
  start,
  submitChange,
} from './personnel/exit';
import { approve, pending } from './personnel/lifecycle';
import { salaryShown } from './personnel/masked';
import { rehireTerms, rosterDay, verifyAgain } from './personnel/rehire';
import { entry, fresh, round, sendBack, signal } from './personnel/retest';

const mode = round();
const person = '合成返聘员';

// 只能打开要求的第二张单。失败重试后退回第一张不算成功。
async function second(page: Page, user: string, company: string) {
  await login(page, user);
  await openPage(page, 'my-entry');
  await page.locator('header .ant-select-selector').first().click();
  const read = page.waitForResponse((r) => r.url().endsWith('/my-entry/read'));
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '入职单 2' })
    .click();
  const receipt = await read;
  expect(receipt.status()).toBe(200);
  await expect(page.locator('header .ant-select-selection-item')).toHaveText(
    '入职单 2',
  );
  await expect(page.getByText(company, { exact: false }).first()).toBeVisible();
}

// 甲在职时乙单核对现有资料并提交。已有合格照片时不要求覆盖。
async function current(page: Page) {
  await second(page, 'joiner4', '合成乙公司');
  // 第一次打开只是沿用，写清不用重填，不能说资料变了或被退回。
  await expect(page.getByText(/沿用你现在在用的，不用重填/)).toBeVisible();
  await openForm(page);
  await expect(page.locator('[id="entry-bank.number"]:enabled')).toHaveCount(0);
  await expect(page.getByText(/在用资料已变化|退回原因/)).toHaveCount(0);
  await button(page, '下一步：上传照片和材料').click();
  const both = page.getByRole('checkbox', { name: /一份文件/ });
  await expect(button(page, '下一步：确认并提交')).toBeVisible();
  if ((await both.isVisible()) && (await both.isEnabled())) await both.check();
  for (const slot of ['ID_BOTH', 'BANK_CARD']) {
    const row = page.locator(`[data-entry="${slot}"]`);
    if (await row.getByText('未上传').isVisible())
      await absentMaterial(page, slot);
  }
  // 照片交好后不能自己换，写明要重拍找谁。
  await expect(page.getByText(/要重拍请联系经办 HR 退回/)).toBeVisible();
  await button(page, '下一步：确认并提交').click();
  await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  // 带出的姓名、手机、证件和银行卡只能看，六项都勾过才能提交。
  const checks = page.getByRole('checkbox', { name: /· 确认无误$/ });
  await expect(checks).toHaveCount(6);
  await expect(button(page, '提交给 HR')).toBeDisabled();
  for (const item of await checks.all()) await item.check();
  await button(page, '提交给 HR').click();
  await button(page, '确定提交').click();
  await expect(page.getByText('HR 正在核对你的资料')).toBeVisible();
}

// 先实际完成乙单的送审，保持同一原账号的旧页面开着。
async function submitSecond(page: Page) {
  const rows = await entry(page, '合成离职员');
  await rows.getByRole('button', { name: /^核\s*验$/ }).click();
  await verifyAgain(page);
  await button(page, '核验通过，提交审批').click();
  await button(page, '确定提交').click();
  await expect(button(page, '撤回审批')).toBeVisible();
  if (mode !== 'cut-withdraw') return;
  await button(page, '撤回审批').click();
  await button(page, '确定撤回').click();
  await expect(button(page, '核验通过，提交审批')).toBeEnabled();
}

// 退回和撤回在两个空库中办理，首次 HR 回读前先校验原状态。
async function beforeCut(page: Page, name: string) {
  if (mode !== 'cut') await fresh(page, submitSecond);
  if (mode === 'cut-return')
    await fresh(page, async (p) => {
      await pending(p, name);
      await button(p, '退回').click();
      await p
        .locator('textarea:visible')
        .last()
        .fill('重新核实原公司的工作截止情况');
      await sendBack(p);
    });
  await fresh(page, async (p) => {
    const target = await entry(p, name);
    const expected = mode === 'cut-return' ? '审批退回' : '待核验';
    await expect(target.filter({ hasText: expected })).toHaveCount(1);
  });
}

// 严格控制首读顺序，尤其不能先让本人打开乙单触发再计算。
test('R2 P74 P85 P103 截止后首次待核回读', async ({ page }) => {
  test.skip(!['cut', 'cut-return', 'cut-withdraw'].includes(mode ?? ''));
  await current(page);
  const name = '合成离职员';
  await beforeCut(page, name);
  await signal('cut');
  await fresh(page, async (p) => {
    const rows = await entry(p, name);
    await expect.soft(rows.filter({ hasText: '待补交' })).toHaveCount(1);
    await expect
      .soft(rows.filter({ hasText: /待核验|审批退回/ }))
      .toHaveCount(0);
    await expect
      .soft(rows.getByRole('button', { name: /核\s*验/ }))
      .toHaveCount(0);
  });
  await page.reload();
  await expect(page).toHaveURL(/auth\/login/);
  // 旧登录核对完才推进登录时刻，否则分不清是被结束还是自然到期。
  await signal('login');
  await fresh(page, async (p) => {
    await login(p, 'joiner4');
    await expect(
      p.getByText('合成乙公司', { exact: false }).first(),
    ).toBeVisible();
    await expect(p.locator('header .ant-select-selector')).toHaveCount(0);
    // 打开就是补交页。原工作截止后证件和银行卡都要重新拍，没补齐不能提交。
    await expect(
      p.getByRole('heading', { name: /要补交的 \d+ 项/ }),
    ).toBeVisible();
    // 证件从两面分开拍开始，和银行卡一共三行，每行都写原因并能上传。
    for (const slot of ['ID_FRONT', 'ID_BACK', 'BANK_CARD']) {
      const row = p.locator(`li[data-entry="${slot}"]`);
      await expect(row).toContainText('请重新拍摄并上传');
      await expect(row.locator('input[type=file]')).toBeAttached();
    }
    await expect(button(p, '提交补交内容')).toBeDisabled();
  });
});

// 甲已经结束时只应有乙一张新单。保存新卡并上传本次原件，再从甲撤销离职。
test('R2 P85 P86 P108 乙换卡未送审时恢复甲', async ({ page }) => {
  test.skip(mode !== 'restore');
  await login(page, 'joiner1');
  await expect(page.locator('li[data-entry="profile"]')).toBeVisible();
  await expect(page.locator('header .ant-select-selector')).toHaveCount(0);
  await expect(
    page.getByText('合成乙公司', { exact: false }).first(),
  ).toBeVisible();
  await returningProfile(page, true);
  await upload(page);
  await fresh(page, async (p) => {
    const row = await exitRow(p, person);
    await row.getByRole('button', { name: '撤销离职' }).click();
    await submitChange(p, '108-撤销');
    await expect(row).toContainText('审批中');
  });
  await fresh(page, (p) => approveChange(p, person, '撤销离职', '108-恢复'));
});

// 两端分开断言，HR 403 不能掩盖本人 503。
test('R2 P108 恢复后不能沿用乙旧核验', async ({ page }) => {
  test.skip(mode !== 'restore');
  const rows = await entry(page, person);
  await expect(
    rows.filter({ hasText: /待补交|待填写|待本人确认/ }),
  ).toHaveCount(1);
  await expect(
    rows.getByRole('button', { name: /核\s*验|提交审批/ }),
  ).toHaveCount(0);
});

test('R2 P85 P103 P108 本人重新确认现卡', async ({ page }) => {
  test.skip(mode !== 'restore');
  await second(page, 'joiner1', '合成乙公司');
  const box = page.locator('body');
  // 待补交时直接就是补交页，变过的内容逐项勾选后才能提交。
  await expect(page.getByText('核对并确认', { exact: true })).toBeVisible();
  const checks = page.getByRole('checkbox', { name: /· 确认无误$/ });
  await expect(checks.first()).toBeVisible();
  await expect(
    page.getByRole('checkbox', { name: '银行卡号 · 确认无误' }),
  ).not.toBeChecked();
  await expect(button(page, '提交补交内容')).toBeDisabled();
  await expect(box.getByText(/银行卡号|工资卡号/).first()).toBeVisible();
  await expect(page.locator('[id="entry-bank.number"]:enabled')).toHaveCount(0);
  await expect
    .poll(async () => {
      const content = await box.innerText();
      return content.includes(returningCard(false));
    })
    .toBe(true);
  const value = await box.innerText();
  expect(value.includes(returningCard(true))).toBe(false);
});

// 乙入职后再办离职，历史中已有甲的第一份离职，只能按乙号和状态取这次提交。
test('R2 P37 乙末日和离职确认', async ({ page }) => {
  test.skip(mode !== 'trip');
  await start(page, person);
  await details(page);
  await button(page, '提交审批').click();
  await button(page, '确定提交').click();
  const row = page.locator('tr.vxe-body--row').filter({ hasText: 'NT00001' });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('审批中');
  await fresh(page, async (p) => {
    await pending(p, person);
    await approve(p, person, '37-乙离职');
  });
  await signal('cut');
  await fresh(page, async (p) => {
    await login(p, 'independent_checker');
    await openPage(p, 'personnel/exit');
    const target = p
      .locator('tr.vxe-body--row')
      .filter({ hasText: person })
      .filter({ hasText: '待确认' });
    await expect(target).toHaveCount(1);
    await target.getByRole('button', { name: '确认离职' }).click();
    await button(p, '确认离职').last().click();
    await expect(target).toHaveCount(0);
  });
});

test('R2 P37 返回甲本人选单与提交', async ({ page }) => {
  test.skip(mode !== 'trip');
  const date = await rosterDay(page);
  await page.getByText('已离职', { exact: true }).first().click();
  const former = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: person })
    .filter({ hasText: 'NT00001' });
  await former.getByRole('button', { name: '重新入职' }).click();
  await rehireTerms(page, date, '合成甲公司');
  await button(page, '发给员工填写').click();
  await button(page, '确认').click();
  await expect(page.locator('#entry-login')).toHaveCount(0);
  await fresh(page, async (p) => {
    await second(p, 'joiner1', '合成甲公司');
    await openForm(p);
    await input(p, 'phone', '13900000528');
    await button(p, '下一步：上传照片和材料').click();
    await upload(p);
  });
});

// 页面送审、批准、到岗后再登录名册。区分甲公司的原号和上一段乙公司的工号。
test('R2 回甲原工号和详情', async ({ page }) => {
  test.skip(mode !== 'trip');
  const date = await rosterDay(page);
  const row = page.locator('tr.vxe-body--row').filter({ hasText: person });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('ST00001');
  await expect(row).toContainText('合成甲公司');
  await button(page, person).click();
  const detail = page
    .locator('header')
    .filter({ hasText: person })
    .locator('..');
  await expect(detail).toContainText(date);
  await expect(detail).toContainText('ST00001');
  await expect(detail).toContainText('正式');
  await salaryShown(detail, '6,250.00 元/月');
});
