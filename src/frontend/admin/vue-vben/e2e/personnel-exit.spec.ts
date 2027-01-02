// 图45～48，正式离职单只在测试用岗位与账套中办理。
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
test.skip(
  process.env.PER_EXIT_DELAY === '1' ||
    process.env.PER_EXIT !== '1' ||
    process.env.PER_LIFECYCLE !== '1',
  '需要离职专用授权和独立在职员工',
);
const leaver = '合成离职员';
// 独立复核工作台的关联申请，标题和筛选值都必须与原离职区分。
const changeDate = '改离职日期';
const cancelExit = '取消离职';
const revokeExit = '撤销离职';

// 让真实写入成功后丢失回执，浏览器只能查询原号，不得再次发起。
async function lostReceipt(page: Page) {
  let writes = 0;
  let status = 0;
  let original = '';
  // 只截断这一次真实写入后的响应。
  await page.route('**/exits/issue', async (route) => {
    writes++;
    original = route.request().postDataJSON().requestId;
    const response = await route.fetch();
    status = response.status();
    await page.context().setOffline(true);
    await route.abort('internetdisconnected');
  });
  await button(page, '保存草稿').click();
  await expect(button(page, '查询结果')).toBeEnabled({ timeout: 15_000 });
  expect(status).toBe(200);
  await page.context().setOffline(false);
  await checkReceipt(page, original);
  expect(writes).toBe(1);
}

// 按受理号核对原工作，只读回查完成后才能继续提交。
async function checkReceipt(page: Page, original: string) {
  const read = page.waitForRequest(
    (r) => r.url().endsWith('/approvals/compare'),
    { timeout: 9000 },
  );
  await button(page, '查询结果').click();
  const request = await read;
  expect(original).toBeTruthy();
  expect(request.postDataJSON().requestId === original).toBe(true);
  await expect(button(page, '查询结果')).toHaveCount(0);
  await expect(button(page, '提交审批')).toBeEnabled();
}

// 保存草稿回执丢失后回查同一单再送审。
test('离职发单', async ({ page }) => {
  await start(page, leaver);
  await details(page);
  await lostReceipt(page);
  await submitExit(page, leaver, '47-submit');
});

// 审批人核对交接并同意。
test('离职审批', async ({ page }) => {
  await pending(page, leaver);
  await shot(page, '47-review');
  await expect(page.getByText('个人原因', { exact: true })).toBeVisible();
  await expect(page.getByText('归还工作服').first()).toBeVisible();
  await approve(page, leaver, '47-approved');
});

// 末日仍在册，改期和取消均需重新送审，预览不改变原单。
test('离职末日', async ({ page }) => {
  const row = await exitRow(page, leaver);
  await expect(row).toContainText('待离职');
  await shot(page, '45-ready');
  await previewChange(page, row);
  await openPage(page, 'personnel');
  await page.reload();
  await expect(button(page, leaver)).toBeVisible({ timeout: 12_000 });
  const active = page.locator('tr.vxe-body--row').filter({ hasText: leaver });
  await expect(active).toHaveCount(1);
  await expect(active).toContainText('ST00003');
  await expect(active).toContainText('待离职');
  await shot(page, '45-active');
});

// 原单仅预览，不提交改期或取消。
async function previewChange(page: Page, row: Locator) {
  await row.getByRole('button', { name: '改日期' }).click();
  await page.waitForLoadState('networkidle');
  await expect(
    page.getByText('新最后工作日', { exact: false }).first(),
  ).toBeVisible();
  await shot(page, '48-date');
  await modalWidth(page, '.ant-picker:visible');
  await modalWidth(page, 'textarea:visible');
  await button(page, '取消').last().click();
  await row.getByRole('button', { name: '取消离职' }).click();
  await modalWidth(page, 'textarea:visible');
  await shot(page, '48-cancel');
  await button(page, '不取消').click();
  await expect(button(page, '不取消')).toHaveCount(0);
}

// 日期与原因分别占一行，不能窄到只能逐字换行。
async function modalWidth(page: Page, field: string) {
  const width = await page
    .locator(field)
    .last()
    .evaluate((el) => el.clientWidth);
  expect(width).toBeGreaterThan(170);
}

// 图45 逐格检查工号和全部操作在可见范围。
test('离职列宽', async ({ page }) => {
  const row = await exitRow(page, leaver);
  await expect(row.getByRole('button', { name: '取消离职' })).toBeInViewport({
    ratio: 1,
  });
  // 单元格内不得裁掉工号或按钮。
  for (const field of ['ST00003', '取消离职']) {
    const cell = row.locator('td .vxe-cell').filter({ hasText: field }).last();
    const fits = await cell.evaluate((el) => el.scrollWidth <= el.clientWidth);
    expect.soft(fits, field).toBe(true);
  }
});

// 另一位在职人员独立走退回、修改、撤回和作废。
const returned = '合成异动员';
// 退回分支直接提交，不通过暂存回查。
test('离职分支发起', async ({ page }) => {
  await start(page, returned);
  await details(page);
  await submitExit(page, returned, '47-branch');
});

// 退回原因由审批人填写，退回后已办有据可查。
test('离职退回', async ({ page }) => {
  await pending(page, returned);
  await expect(button(page, '同意')).toBeEnabled();
  await shot(page, '47-return');
  await expect(page.getByText('个人原因', { exact: true })).toBeVisible();
  await button(page, '退回').click();
  await page.locator('textarea:visible').last().fill('请写清交接时间');
  const [changed] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/approvals/change'), {
      timeout: 9000,
    }),
    button(page, '退回给经办人').click(),
  ]);
  expect(changed.status()).toBe(200);
  await expect(button(page, '退回给经办人')).toHaveCount(0);
  await expect(button(page, '退回')).toHaveCount(0);
  await handledReturn(page);
});

// 只核对这位员工的离职记录，不能把入职审批当作退回依据。
async function handledReturn(page: Page) {
  await openPage(page, 'workbench/handled');
  await expect(
    page
      .locator('tr.vxe-body--row')
      .filter({ hasText: returned })
      .filter({ hasText: '员工离职' }),
  ).toContainText('退回');
  await shot(page, '28-exit');
}

// 退回和撤回自动创建可修改的修订，原审批记录仍保留。
async function revise(page: Page) {
  const row = await exitRow(page, returned);
  await shot(page, '45-returned');
  await expect(row).toContainText('待提交');
  await expect(row.getByRole('button', { name: '继续填写' })).toBeVisible();
  return row;
}

// 保留退回前的事项并按审批意见补时间。
test('离职退后重送', async ({ page }) => {
  const row = await revise(page);
  await row.getByRole('button', { name: '继续填写' }).click();
  await expect(page.getByLabel('交接事项')).toHaveValue('归还工作服');
  await page.getByLabel('说明', { exact: true }).fill('末日下班前交还接收人');
  await submitExit(page, returned, '47-revise');
  await expect(row).toContainText('审批中');
});

// 本人撤回仍在审批中的修订。
test('离职撤回', async ({ page }) => {
  const row = await exitRow(page, returned);
  await row.getByRole('button', { name: /撤\s*回/ }).click();
  await expect(page.getByText('撤回后需要重新提交审批。')).toBeVisible();
  await button(page, '撤回').last().click();
  await expect(row).toContainText('待提交');
  await shot(page, '45-withdrawn');
});

// 只删除未送审修订，不撤销其他员工的安排。
test('离职作废', async ({ page }) => {
  const row = await revise(page);
  await row.getByRole('button', { name: /删\s*除/ }).click();
  await expect(page.getByText('删除这份未提交的离职草稿吗？')).toBeVisible();
  const [voided] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/drafts/revision/void')),
    button(page, '删除').last().click(),
  ]);
  expect(voided.status()).toBe(200);
  await expect(row).toHaveCount(0);
  await expect(row.getByRole('button', { name: /删\s*除/ })).toHaveCount(0);
  await shot(page, '45-void');
});

// 另一张单改期后申请取消，原单获批前保持不变。
const changeName = '合成归档甲';

// 为日期变动和取消申请准备另一份原单。
test('离职更改样本', async ({ page }) => {
  await start(page, changeName);
  await details(page);
  await submitExit(page, changeName, '47-change');
});

// 先独立核准原离职，再办理改动。
test('离职更改前同意', async ({ page }) => {
  await pending(page, changeName);
  await approve(page, changeName, '47-change-approved');
});

// 改期审批时原截止、申请日期及进度必须完整可见。
async function checkSituation(row: Locator) {
  const cell = row
    .locator('td .vxe-cell')
    .filter({ hasText: '审批中' })
    .first();
  const height = await cell.evaluate((el) => ({
    available: el.clientHeight,
    required: el.scrollHeight,
  }));
  expect(height.required).toBeLessThanOrEqual(height.available);
}

// 提交新截止前不动原日期，分别核对日期与进度。
test('离职改期申请', async ({ page }) => {
  const row = await exitRow(page, changeName);
  const next = await later(row);
  await row.getByRole('button', { name: '改日期' }).click();
  const field = page.locator('.ant-picker-input input:visible').last();
  await field.click();
  const date = page.locator(`.ant-picker-cell[title="${next}"]:visible`);
  // 日历画出来再判断。月底时下一个自然日可能在下月日历。
  await expect(page.locator('.ant-picker-cell:visible').first()).toBeVisible();
  if ((await date.count()) === 0)
    await page.locator('.ant-picker-header-next-btn:visible').click();
  await date.first().click();
  await submitChange(page, '48-sent');
  await expect(row).toContainText('审批中');
  expect(await later(row)).toBe(next);
  await expect(row).toContainText(next);
  await shot(page, '48-waiting');
  await checkSituation(row);
});

// 复核改期申请的标题、筛选和审批结果。
test('离职改期同意', async ({ page }) => {
  await approveChange(page, changeName, changeDate, '48-approved');
});

// 改期获批才更新末日，随后对同一份离职申请取消。
test('取消离职申请', async ({ page }) => {
  const row = await exitRow(page, changeName);
  await shot(page, '48-changed');
  const original = page.locator('tr.vxe-body--row').filter({ hasText: leaver });
  await expect(row).toContainText(await later(original));
  await row.getByRole('button', { name: '取消离职' }).click();
  await submitChange(page, '48-request-cancel');
  await expect(row).toContainText('审批中');
});

// 原安排取消也要独立审批。
test('取消离职同意', async ({ page }) => {
  await approveChange(page, changeName, cancelExit, '48-cancel-approved');
});

// 重新登录核对原单关闭且不能继续确认。
test('取消离职回读', async ({ page }) => {
  const row = await exitRow(page, changeName);
  await shot(page, '48-cancel-result');
  await expect(row).toContainText('已取消');
  await expect(row.getByRole('button', { name: '确认离职' })).toHaveCount(0);
});

// 正式确认前就应移出在职名册，作废和取消不受影响。
test('离职次日切换', async ({ page }) => {
  await nextDay();
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(button(page, changeName)).toHaveCount(1);
  await expect(button(page, returned)).toHaveCount(1);
  await shot(page, '45-cut');
  await expect(button(page, leaver)).toHaveCount(0);
});

// 无发起资格的独立确认人只获本人的办理动作。
test('离职正式确认', async ({ page }) => {
  await confirmExit(page, leaver);
});

// 确认人办完即失去待办，原经办人仍可查看办结单。
test('离职办结列表', async ({ page }) => {
  const row = await exitRow(page, leaver);
  await expect(row).toContainText('已离职');
  await expect(row).toContainText('ST00003');
  await expect(row.getByRole('button', { name: '撤销离职' })).toBeInViewport({
    ratio: 1,
  });
  await shot(page, '45-complete');
});

// 已办离职可由花名册查到原工作并查看详情，原工号保持不变。
test('离职办结名册', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(button(page, leaver)).toHaveCount(0);
  await page.getByText('已离职', { exact: true }).first().click();
  await expect(button(page, leaver)).toBeVisible();
  await expect(
    page.locator('tr').filter({ hasText: leaver }).first(),
  ).toContainText('ST00003');
  await shot(page, '34-exit');
  await button(page, leaver).click();
  await expect(page.getByText('员工详情', { exact: true })).toBeVisible();
  const header = page.locator('header').filter({ hasText: leaver });
  await expect(header).toContainText('ST00003');
  await expect(header).toContainText('已离职');
  await shot(page, '36-exit');
});

// 未完成交接不阻止确认，办结后仍能查看原经办人填写的交接。
test('离职交接回读', async ({ page }) => {
  const row = await exitRow(page, leaver);
  await row.getByRole('button', { name: '更新交接' }).click();
  await expect(page.getByText('归还工作服', { exact: true })).toBeVisible();
  await expect(page.getByText('工资结清', { exact: true })).toBeVisible();
  await expect(
    page.locator('tr').filter({ hasText: '归还工作服' }),
  ).toContainText('合成报到员未完成与接收人约好归还时间');
  await shot(page, '47-handover');
  await expect(page.getByText('名称未设置', { exact: true })).toHaveCount(0);
});

// 已确认的离职只通过关联更正撤销，不能沿用未离职时的取消。
test('撤销离职申请', async ({ page }) => {
  const row = await exitRow(page, leaver);
  await expect(row.getByRole('button', { name: '取消离职' })).toHaveCount(0);
  await row.getByRole('button', { name: '撤销离职' }).click();
  await expect(page.getByText('撤销合成离职员的离职')).toBeVisible();
  await submitChange(page, '48-revoke');
  await expect(row).toContainText('审批中');
});

// 已经离职的更正必须再次审批。
test('撤销离职同意', async ({ page }) => {
  await approveChange(page, leaver, revokeExit, '48-revoked');
});

// 恢复在职时原单不再显示清除计划，也不能再次更正。
test('撤销离职回读', async ({ page }) => {
  const row = await exitRow(page, leaver);
  await shot(page, '45-revoked');
  await expect(row).toContainText('已取消');
  await expect(row).toContainText('离职已撤销，已恢复在职');
  await expect(row).not.toContainText(/暂缓清除|预计清除/);
  await expect(
    row.getByRole('button', { name: /日期延后|撤销离职/ }),
  ).toHaveCount(0);
  await expect(row.getByRole('button', { name: /查\s*看/ })).toBeVisible();
});

// 撤销后原工作回到在职，不得另开新工号或留下重复的已离职行。
test('撤销离职名册', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, leaver)).toHaveCount(1);
  await expect(
    page.locator('tr').filter({ hasText: leaver }).first(),
  ).toContainText('ST00003');
  await shot(page, '33-revoked');
  const listed = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-daily/list'),
  );
  await page.getByText('已离职', { exact: true }).first().click();
  const response = await listed;
  expect(response.status()).toBe(200);
  await expect(button(page, leaver)).toHaveCount(0);
});

// 恢复在职后，从现行名册进入同一工作，核实详情没有遗留离职状态。
test('撤销离职详情', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, leaver).click();
  await expect(page.getByText('员工详情', { exact: true })).toBeVisible();
  const header = page.locator('header').filter({ hasText: leaver });
  await expect(header).toContainText('ST00003');
  await expect(header).toContainText('正式');
  await expect(header).not.toContainText('已离职');
  await shot(page, '36-restored');
});
