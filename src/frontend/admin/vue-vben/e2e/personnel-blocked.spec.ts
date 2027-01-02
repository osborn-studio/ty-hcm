// 0018 · 分离发起与处置账号，只按本次受阻详情办理。
import type { Page, Response } from '@playwright/test';

import { readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { input } from './personnel/applicant';
import { button, desktop, login, openPage, shot } from './personnel/browser';
import { review, verifyAgain } from './personnel/rehire';

desktop();
test.skip(process.env.PER_INTAKE_FIXTURE !== '1', '需启用受阻样本');

// 处置入口只通过当前账号的待办页签打开。
async function blocked(page: Page) {
  await login(page, 'reviewer_resolver');
  await openPage(page, 'workbench/pending');
  await page.getByText('卡住的单据', { exact: false }).first().click();
  await expect(
    page.getByText('为什么卡住', { exact: true }).first(),
  ).toBeVisible();
}

// 与图29相同的桌面宽度下，时长和经办人不能被右侧操作列盖住。
test('图29 桌面受阻列表同屏显示经办人和操作', async ({ page }) => {
  await blocked(page);
  await expect(button(page, '处理').first()).toBeVisible();
  const body = page
    .locator('.vxe-table--main-wrapper .vxe-table--body-wrapper:visible')
    .first();
  await expect(body).toBeVisible();
  await shot(page, '29-columns');
  const overlap = await body.evaluate(
    (node) => node.scrollWidth - node.clientWidth,
  );
  expect(overlap).toBeLessThanOrEqual(1);
});

// 按员工所在行处理，不能误选另一张卡住的单。
async function processTicket(page: Page, name: string) {
  await page.getByPlaceholder('请输入姓名或工号').fill(name);
  await button(page, '搜索').click();
  await expect(button(page, '处理')).toHaveCount(1);
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  const reply = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/approvals/compare'),
  );
  await button(page, '处理').click();
  await expect(page.getByText('处理卡住的单据', { exact: true })).toBeVisible();
  const response = await reply;
  expect(response.status()).toBe(200);
  const { comparison } = await response.json();
  return comparison.actions ?? [];
}

// 二次确认后回读，必须已离开受阻列表。
async function resolved(page: Page, name: string, action: RegExp | string) {
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/approvals/change'),
  );
  await page
    .locator('.ant-modal')
    .getByRole('button', { name: action })
    .click();
  const result = await changed;
  expect(result.status()).toBe(200);
  const { execution, state } = await result.json();
  if (action === '恢复查验') expect(execution).toBe('READY');
  else expect(state).toBe('PENDING');
  await expect(page.getByText('处理卡住的单据', { exact: true })).toHaveCount(
    0,
  );
  await expect(page.getByText(name, { exact: true })).toHaveCount(0);
}

// 审批资格恢复后要重查审批人，并由独立账号确认。
test('图29、30、32 卡住的审批重新派给合格人', async ({ page }) => {
  await blocked(page);
  await expect(
    page.getByText('合成审批员', { exact: true }).first(),
  ).toBeVisible();
  await shot(page, '29');
  const actions = await processTicket(page, '合成审批员');
  await expect(page.getByText('提交', { exact: true }).last()).toBeVisible();
  expect(actions).toContain('REASSIGN');
  await expect(button(page, '换审批人')).toBeEnabled();
  await page
    .locator('textarea:visible')
    .fill('原审批资格已恢复，依据当前规则重新分派');
  await shot(page, '30');
  await button(page, '换审批人').click();
  await expect(page.getByText('交给现在能审批的人？')).toBeVisible();
  await shot(page, '32-reassign');
  await resolved(page, '合成审批员', /^确\s*定$/);
});

// 到岗日解除锁定，恢复查验不等于直接入册。
for (const name of ['合成报到员', '合成提前员']) {
  test(`图31、32 解除锁定后恢复查验 ${name}`, async ({ page }) => {
    const suffix = name === '合成报到员' ? '' : '-early';
    await blocked(page);
    const actions = await processTicket(page, name);
    await expect(page.getByText('实际到岗日被锁').first()).toBeVisible();
    await shot(page, `31${suffix}`);
    await expect(page.getByText('同意', { exact: true }).last()).toBeVisible();
    expect(actions).toContain('RESTORE');
    await expect(button(page, '恢复查验')).toBeEnabled();
    await button(page, '恢复查验').click();
    await expect(
      page.getByText('恢复到岗查验，按实际日期重新送审？'),
    ).toBeVisible();
    await shot(page, `32-restore${suffix}`);
    await resolved(page, name, '恢复查验');
  });
}
// 原经办人重新打开名册，重派和恢复查验都不能让员工提前在职。
test('受阻处置后回查在职和待入职', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(page.getByText(/合成报到员|合成审批员|合成提前员/)).toHaveCount(
    0,
  );
  await page.getByText('待入职', { exact: true }).first().click();
  for (const name of ['合成审批员', '合成报到员', '合成提前员']) {
    await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  }
  await shot(page, '29-after');
});

// 经办详情按当前阶段授权，不应把处置人的历史读权带到另一账号。
async function original(page: Page, name: string) {
  await login(page);
  await openPage(page, 'personnel/entry');
  await expect(
    page.getByText('合成审批员', { exact: true }).first(),
  ).toBeVisible();
  await page.locator('input.ant-input').first().fill(name);
  await button(page, '搜索').click();
  await expect(button(page, '查看')).toHaveCount(1);
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  const detail = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-verify/read'),
  );
  await button(page, '查看').click();
  const response = await detail;
  expect(response.status()).toBe(200);
  await expect(
    page.getByRole('heading', { exact: true, level: 1, name: `${name}入职` }),
  ).toBeVisible();
  return response.json();
}

// 只有获权返回记录时才显示操作和办理人。
async function historyFor(page: Page, stage: string, count: number) {
  const history = page.getByText('办理记录', { exact: true });
  if (!count) return expect(history).toHaveCount(0);
  await expect(history).toBeVisible();
  const label = stage === 'PENDING' ? '提交审批' : '审批通过';
  await expect(page.getByText(label, { exact: true }).last()).toBeVisible();
}

// 重派不跳过审批，未恢复的单据保留受阻进度，恢复后仍应重验。
for (const [name, expected, figure] of [
  ['合成审批员', 'PENDING', '30-detail'],
  ['合成报到员', 'ARRIVAL', '31-detail'],
  ['合成提前员', 'ARRIVAL', '31-early-detail'],
] as const) {
  test(`受阻处置后原单记录 ${name}`, async ({ page }) => {
    const { progress, records, stage } = await original(page, name);
    expect(stage).toBe(expected);
    await expect(
      page.getByText(progress, { exact: true }).last(),
    ).toBeVisible();
    await shot(page, figure);
    expect(progress).toBe(expected === 'PENDING' ? '审批中' : '待到岗');
    await historyFor(page, expected, records?.length ?? 0);
  });
}

// 恢复后的到岗原单只能办成一次。先核对在职内没有该人，完成后重新读取。
test('受阻补验-恢复后办成一份入职', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(button(page, '合成报到员')).toHaveCount(0);
  await openPage(page, 'personnel/entry');
  await page
    .locator('tr[rowid]')
    .filter({ hasText: '合成报到员' })
    .getByRole('button', { name: '确认到岗' })
    .click();
  await expect(page.getByText('实际到岗日期')).toBeVisible();
  await shot(page, '31-恢复后再次办理');
  await completeArrival(page);
  await page.reload();
  await openPage(page, 'personnel');
  await expect(button(page, '合成报到员')).toHaveCount(1);
  await shot(page, '31-恢复后入册');
});

// 首次查验已登记，原单没有输入项时沿用原始事实。
async function completeArrival(page: Page) {
  await expect(page.getByLabel(/实际到岗日期/)).toBeDisabled();
  await page.getByRole('checkbox', { name: /本人、证件/ }).check();
  await button(page, '已到岗').click();
  await expect(page.getByRole('heading', { name: '已入职' })).toBeVisible();
  await button(page, '返回').click();
  const row = page.locator('tr[rowid]').filter({ hasText: '合成报到员' });
  await expect(row).toContainText('已入职');
  await expect(row.getByRole('button', { name: '确认到岗' })).toHaveCount(0);
}

// 仅向隔离账套发出预定义的目录变更，等待新版本已发布。
async function approvalAccess(action: 'restore' | 'revoke') {
  const root = process.env.PER_RUN;
  if (!root || !/^\/tmp\/per0018\.\w+$/.test(root))
    throw new Error('缺少隔离环境');
  const marker = join(root, action);
  await writeFile(marker, '', { flag: 'wx' });
  await expect
    .poll(() => readFile(`${marker}.done`, 'utf8').catch(() => undefined))
    .toBe('');
}

// 只核对本次审批预览或确认的权限响应，再检查刷新后的待办。
async function rejectedApproval(page: Page) {
  const result = page.waitForResponse(
    (r) =>
      r.url().endsWith('/approvals/change') ||
      r.url().endsWith('/approvals/preview'),
  );
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
  const response = await result;
  expect(response.status()).toBe(403);
  await page.reload();
  await expect(
    page.getByText('我的待办', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.getByText('合成审批员', { exact: true })).toHaveCount(0);
}

// 审批人打开原单后失去证件原件用途，已打开的办理页同样不能批准。
if (process.env.PER_CHECK_ACCESS === '1') {
  test('撤权后已打开的审批不能继续', async ({ page }) => {
    await review(page, '合成审批员');
    await button(page, '同意').click();
    await approvalAccess('revoke');
    try {
      await rejectedApproval(page);
    } finally {
      await approvalAccess('restore');
    }
  });
}

// 重派后独立审批人有办理资格，提交人只回看同一员工进度。
test('受阻补验-换人后继续审批', async ({ page }) => {
  await review(page, '合成审批员');
  await button(page, '同意').click();
  // 按钮在提交途中就会消失，须等批准成功返回后再查已办。
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/approvals/change'),
  );
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
  const reply = await changed;
  expect(reply.status()).toBe(200);
  await expect(button(page, '同意')).toHaveCount(0);
  await openPage(page, 'workbench/handled');
  await expect(
    page.locator('tr[rowid]').filter({ hasText: '合成审批员' }).first(),
  ).toContainText('同意');
  await shot(page, '30-重派同意');
});

// 只在串行用例的内存里比较核验签署，不输出或保存人员资料。
interface Signature {
  decidedAt?: string; // 原核验时刻
  item: string; // 核验项
  reviewer?: string; // 原核验人
  state: string; // 本次核验状态
}
const originalReviews = new Map<
  string,
  Pick<Signature, 'decidedAt' | 'reviewer'>
>();

// 每通过一项都会回读，捕获送审前最后一次十项全通过的版本。
async function allSigned(response: Response) {
  if (!response.url().endsWith('/enterprise-personnel-verify/read'))
    return false;
  const { items } = await response.json();
  return (
    items?.length === 10 && items.every((v: Signature) => v.state === 'PASSED')
  );
}

// 在本次核验提交前记录原核验人和核验时刻。
async function signedBeforeSubmit(page: Page) {
  originalReviews.clear();
  const [response] = await Promise.all([
    page.waitForResponse(allSigned, { timeout: 45_000 }),
    verifyAgain(page),
  ]);
  const { items } = await response.json();
  for (const { decidedAt, item, reviewer } of items) {
    expect(Boolean(reviewer && decidedAt)).toBe(true);
    originalReviews.set(item, { decidedAt, reviewer });
  }
  expect(originalReviews.size).toBe(10);
}

// 用项目名配对，不依赖补交前后的展示顺序。
function sameSignatures(items: Signature[], changed = false) {
  const retained = items.filter((row) => !changed || row.item !== 'phone');
  expect(new Set(retained.map((row) => row.item)).size).toBe(changed ? 9 : 10);
  for (const { decidedAt, item, reviewer } of retained) {
    const prior = originalReviews.get(item);
    expect(
      Boolean(
        prior && prior.reviewer === reviewer && prior.decidedAt === decidedAt,
      ),
      item,
    ).toBe(true);
  }
}

// 提交后立即撤回，没有变更用工安排和本人资料。
async function withdrawVerified(page: Page) {
  await button(page, '撤回审批').click();
  const saved = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-verify/read'),
  );
  await button(page, '确定撤回').click();
  const result = await saved;
  const data = await result.json();
  sameSignatures(data.items);
  expect(data.items.map((item: { state: string }) => item.state)).toEqual(
    Array.from({ length: 10 }, () => 'PASSED'),
  );
}

// 原经办每次重新从列表定位同一笔本人稿。
async function verificationRow(page: Page) {
  await login(page);
  await openPage(page, 'personnel/entry');
  return page.locator('tr[rowid]').filter({ hasText: '合成核验员' });
}

// 核对十项原结果和列表进度，不把待核验状态当作结果保留。
async function submitAndWithdraw(page: Page) {
  const source = await verificationRow(page);
  await source.getByRole('button', { name: /^核\s*验$/ }).click();
  await signedBeforeSubmit(page);
  await button(page, '核验通过，提交审批').click();
  await button(page, '确定提交').click();
  await withdrawVerified(page);
  await shot(page, '15-撤回保留核验');
  await page.getByText('返回员工入职').click();
  await expect(source).toContainText('待核验');
}

// 撤回后的本人稿，只点名已通过的手机号补交。
async function returnPhone(page: Page) {
  const source = await verificationRow(page);
  await source.getByRole('button', { name: /^核\s*验$/ }).click();
  const phone = page.locator('tr').filter({
    has: page.getByRole('rowheader', { exact: true, name: '手机号' }),
  });
  await expect(phone).toBeVisible();
  await phone.getByRole('checkbox', { name: '退回' }).check();
  await phone.locator('input.ant-input').fill('请核对本人联系电话');
  await button(page, '退回本人补交 1 项').click();
  await button(page, '确定退回').click();
  await expect(source).toContainText('补交');
}

// 本人专号只修改退回项，其他已通过资料不重填。
async function changePhone(page: Page) {
  const root = process.env.PER_RUN;
  if (!root || !/^\/tmp\/per0018\.\w+$/.test(root))
    throw new Error('缺少隔离环境');
  await login(
    page,
    await readFile(join(root, 'tmp', 'verify-applicant'), 'utf8'),
  );
  await expect(page.getByText('要补交的 1 项')).toBeVisible();
  await expect(page.getByText('请核对本人联系电话').first()).toBeVisible();
  await expect(page.locator('input[id^=entry-]:enabled:visible')).toHaveCount(
    1,
  );
  await input(page, 'phone', '13900000087');
  await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  await button(page, '提交补交内容').click();
  await button(page, '确定提交').click();
  await expect(page.getByText('HR 正在核对你的资料')).toBeVisible();
}

// 只断言项目名称及状态，不在失败消息内带入提交内容。
function verifyPhoneOnly(items: { item: string; state: string }[]) {
  expect(items.length).toBe(10);
  expect(items.filter((r) => r.state === 'PASSED').length).toBe(9);
  const pending = items.filter((r) => r.state === 'PENDING').map((r) => r.item);
  expect(pending).toEqual(['phone']);
}

// 原单重开后仅手机为待核验，其他九项继续展示原结论。
async function readPhone(page: Page) {
  const source = await verificationRow(page);
  const read = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-verify/read'),
  );
  await source.getByRole('button', { name: /^核\s*验$/ }).click();
  const response = await read;
  const { items } = await response.json();
  verifyPhoneOnly(items);
  sameSignatures(items, true);
  await expect(
    page.getByRole('radio', { exact: true, name: '通过' }),
  ).toHaveCount(1);
  await expect(page.locator('tr:has(input[value=pass]) th')).toHaveText(
    '手机号',
  );
  await shot(page, '15-只重核手机号');
}

// 四步共用同一笔原单及内存中的核验记录，前一步未完成时停止。
test.describe('撤回补交', () => {
  test.describe.configure({ mode: 'serial' });
  test('受阻补验-核验送审再撤回', async ({ page }) => submitAndWithdraw(page));
  test('撤回后退回本人补交手机号', async ({ page }) => returnPhone(page));
  test('撤回后本人仅更改手机号', async ({ page }) => changePhone(page));
  test('撤回后只重核手机号', async ({ page }) => readPhone(page));
});

// 发单后本人从未填报，取消后仍按原发单姓名核实原单。
test('图10 已取消的未填单按发单姓名搜索', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  const name = '合成填报员';
  const row = page.locator('tr.vxe-body--row').filter({ hasText: name });
  await expect(row).toContainText('待填写');
  await row.getByRole('button', { name: '取消办理' }).click();
  await page.locator('textarea:visible').fill('本人已确认不再办理本次入职');
  await button(page, '确定取消合成填报员的入职吗？').click();
  await expect(row).toContainText('已取消');
  await page.reload();
  await expect(row).toContainText('已取消');
  await findCancelled(page, name);
  await expect(row).toContainText('已取消');
  await shot(page, '10-按发单姓名查取消单');
});

// 同时核对原列表显示、实际关键词和接口筛选结果。
async function findCancelled(page: Page, name: string) {
  await page.locator('input.ant-input').first().fill(name);
  const filtered = page.waitForResponse(
    (r) =>
      r.url().endsWith('/enterprise-personnel/entries/list') &&
      r.request().postDataJSON()?.keyword === name,
    { timeout: 12_000 },
  );
  await button(page, '搜索').click();
  const response = await filtered;
  expect(response.status()).toBe(200);
  const { items } = await response.json();
  expect(items.length).toBe(1);
  expect(items[0].employeeName === name).toBe(true);
  expect(items[0].progress).toBe('已取消');
}
