// 异动联验共用步骤，按本人获权的员工、单据和菜单定位。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect } from '@playwright/test';

import { button, login, openPage, shot } from './browser';
import { salaryShown } from './masked';

// 每种异动选一名独立员工，提前结束只沿用已生效的原岗。
export interface Change {
  kind: string; // 页面上的类型
  person: string; // 合成人名中的业务词
  proof: string; // 详情回读文字
  receive?: boolean; // 另需接收店核实
}

// 只按账套回传日历计算日期。
export function shift(day: string, n: number) {
  const date = new Date(day);
  date.setUTCDate(date.getUTCDate() + n);
  return date.toISOString().slice(0, 10);
}

// 在花名册点进对应员工，保留同一次读取的公司日。
export async function detail(page: Page, person: string) {
  const result = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-daily/list'),
  );
  await openPage(page, 'personnel');
  await button(page, `合成${person}员`).click();
  const response = await result;
  const { day } = await response.json();
  return String(day);
}

// 填选日期并确认收起，防止日期面板遮住下一项。
async function fillDay(page: Page, day: string, index = 0) {
  const date = page.locator('.ant-picker:visible input').nth(index);
  await date.click();
  await date.fill(day);
  await date.press('Enter');
  await expect(date).toHaveValue(day);
  await expect(page.locator('.ant-picker-dropdown:visible')).toHaveCount(0);
}

// 表单标签和选项都从当前可见区域取。
export async function choose(page: Page, label: string, value: string) {
  const field = page.locator('.ant-form-item:visible').filter({
    has: page.locator('label').filter({ hasText: new RegExp(`^${label}$`) }),
  });
  await field.locator('.ant-select:visible').last().click();
  const option = page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: value });
  await option.first().click();
  await expect(page.locator('.ant-select-item-option:visible')).toHaveCount(0);
}

// 同一调动表单分别换岗位、门店和用工公司。
async function transfer(page: Page, person: string) {
  const cross = person === '跨司';
  const store = person === '调店';
  if (cross) await choose(page, '公司', '合成乙公司');
  await choose(page, '门店', store ? '二店' : '一店');
  const post = store ? '接收岗位' : '合成领班';
  await choose(page, '岗位', cross ? '合成店员乙' : post);
  await choose(page, '工资组', store ? '二店月薪组' : '合成月薪组');
}

// 兼岗、支援及提前结束只选择本单所需的字段。
async function assignment(page: Page, kind: string, day: string) {
  if (kind === '临时支援') {
    await choose(page, '支援门店', '二店');
    await choose(page, '支援岗位', '接收岗位');
    await fillDay(page, shift(day, 4), 1);
  }
  if (kind === '增加兼岗') {
    await choose(page, '兼岗门店', '一店');
    await choose(page, '兼岗岗位', '合成领班');
  }
  if (kind === '结束兼岗') await choose(page, '要结束的兼岗', '合成领班');
  if (kind === '支援提前结束') await choose(page, '正在支援', '接收岗位');
}

// 换用工类型同时指定同币种和计薪周期的新工资组。
async function target(page: Page, row: Change, day: string) {
  const { kind, person } = row;
  if (kind === '调店或调岗') await transfer(page, person);
  if (kind === '晋升') await choose(page, '晋升后的岗位', '合成领班');
  if (kind === '变更用工类型') {
    await choose(page, '变更后', '兼职工');
    await choose(page, '工资组', '合成兼职组');
  }
  if (kind === '调薪')
    await page.locator('input[inputmode=decimal]:visible').fill('7600.00');
  await assignment(page, kind, day);
  if (['增加兼岗', '晋升', '调店或调岗'].includes(kind))
    await page.getByRole('radio', { exact: true, name: '是' }).check();
}

// 生效日为次日，提前结束以当日为最后一天。
export async function draft(page: Page, row: Change) {
  await login(page);
  const day = await detail(page, row.person);
  await button(page, '办理异动').click();
  await page.getByRole('radio', { exact: true, name: row.kind }).check();
  await fillDay(page, row.kind.includes('结束') ? day : shift(day, 1));
  await target(page, row, day);
  await page
    .locator('textarea:visible')
    .last()
    .fill(`经双方核实办理${row.kind}`);
  await shot(page, `43-${row.person}-${row.kind}`);
}

// 核对提交结果，后续动作均在新的浏览器上下文进行。
export async function submitChange(page: Page, row: Change) {
  await button(page, '提交审批').click();
  await expect(button(page, '确定提交')).toBeEnabled({ timeout: 8000 });
  await shot(page, `44-${row.person}-${row.kind}`);
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await button(page, '确定提交').click();
  const result = await changed;
  expect(result.status()).toBe(200);
  const receipt = await result.json();
  expect(receipt.state).toBe('PENDING');
  await expect(
    page
      .locator('tr')
      .filter({ hasText: `合成${row.person}员` })
      .first(),
  ).toContainText('审批中');
}

// Vxe 固定操作列单独挂载，用同一行定位，不借用其他员工的按钮。
export async function actionOn(
  page: Page,
  row: Pick<Change, 'kind' | 'person'>,
  action: string,
) {
  const source = page
    .locator('tr[rowid]')
    .filter({ hasText: `合成${row.person}员` })
    .filter({ hasText: row.kind })
    .first();
  await expect(source).toBeVisible();
  const id = await source.getAttribute('rowid');
  const target = page.locator(`tr[rowid="${id}"]`).getByRole('button', {
    name: new RegExp(`^${[...action].join(String.raw`\s*`)}$`),
  });
  await target.first().click();
}

// 仅在当日可执行的原单上操作，核对回执和最新状态。
export async function execute(page: Page, row: Change) {
  await login(page, 'reviewer_second');
  await openPage(page, 'personnel/move');
  await actionOn(page, row, '确认生效');
  const modal = page.getByRole('dialog').last();
  await expect(modal).toContainText(`合成${row.person}员`);
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await modal.getByRole('button', { exact: true, name: '确认生效' }).click();
  const result = await changed;
  expect(result.status()).toBe(200);
  const receipt = await result.json();
  expect(receipt.execution).toBe('APPLIED');
  await expect(modal).toHaveCount(0);
}

// 重新登录后通过花名册打开详情，确认落在正确员工名下。
export async function checkDetail(page: Page, row: Change) {
  await login(page);
  await openPage(page, 'personnel/move');
  await expect(
    page
      .locator('tr')
      .filter({ hasText: `合成${row.person}员` })
      .filter({ hasText: row.kind })
      .first(),
  ).toContainText('已生效');
  const day = await detail(page, row.person);
  await expect(
    page.getByText('员工详情', { exact: true }).last(),
  ).toBeVisible();
  await shot(page, `44-回读-${row.person}-${row.kind}`);
  await verifyResult(page, row, day);
}

// 末日当天仍计入在岗，核实结束日期并保证主岗未改。
async function verifyResult(page: Page, row: Change, day: string) {
  const drawer = page.getByRole('dialog').last();
  await expect(drawer).toContainText(row.proof);
  // 岗位记录一条分两行，地点在上、最后一天在下，按同一条核对。
  if (row.kind.includes('结束'))
    await expect(
      drawer
        .getByRole('listitem')
        .filter({ hasText: row.proof })
        .filter({ hasText: day })
        .first(),
    ).toBeVisible();
  if (['兼岗', '支援'].includes(row.person))
    await expect(
      drawer.locator('tr').filter({ hasText: '主岗' }),
    ).toContainText('合成店员');
  // 日名册使用服务端“兼职工”显示名，必须独立匹配用工类型，不能误命中工资组。
  if (row.person === '用工')
    await expect(drawer.getByText('兼职工', { exact: true })).toBeVisible();
  if (row.person === '调店') await expect(drawer).toContainText('二店月薪组');
  if (row.person === '跨司') {
    await expect(drawer).toContainText('合成乙公司');
    await expect(drawer).toContainText('NT00002');
  }
  if (['用工', '调岗', '调店'].includes(row.person))
    await salaryShown(drawer, '6,300.00 元/月');
}

// 退回后原单应保留，理由与新稿在终审时分别核对。
export async function returnRequest(page: Page, name: string) {
  await button(page, '退回').click();
  const modal = page.getByRole('dialog').last();
  await modal.locator('textarea:visible').last().fill('请补充核实说明');
  await shot(page, `26-退回-${name}`);
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await modal.getByRole('button', { name: '退回给经办人' }).click();
  const response = await changed;
  expect(response.status()).toBe(200);
  await expect(button(page, '退回')).toHaveCount(0);
}

// 撤回与两位办理人分别提出、确认取消，不能提前认定已关闭。
export async function stopChange(page: Page, row: Change, action: string) {
  await login(
    page,
    action === '确认取消' ? 'reviewer_second' : 'unified_member',
  );
  await openPage(page, 'personnel/move');
  await actionOn(page, row, action);
  await confirmAction(page, action);
  const state = action === '撤回' ? '待提交' : '待生效';
  if (action === '确认取消') return;
  const source = page
    .locator('tr[rowid]')
    .filter({ hasText: `合成${row.person}员` })
    .first();
  await expect(source).toContainText(state);
  await shot(page, `41-${action}`);
}

// 取消及复核均有独立原因弹窗。
async function confirmAction(page: Page, action: string) {
  const modal = page.getByRole('dialog').last();
  const confirm = modal.getByRole('button', {
    name: new RegExp(`^${[...action].join(String.raw`\s*`)}$`),
  });
  await expect(confirm).toBeEnabled();
  const done = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await confirm.click();
  if (action !== '撤回') await cancelReason(page, action);
  const response = await done;
  expect(response.status()).toBe(200);
}

// 等待理由弹窗，不能提前点到上一层按钮。
async function cancelReason(page: Page, action: string) {
  await page.locator('textarea:visible').last().fill('双方确认原安排保持不变');
  await page
    .getByRole('dialog')
    .filter({ has: page.locator('textarea:visible') })
    .getByRole('button', { exact: true, name: action })
    .click();
}

// 只按日名册本次授权显示的类型和工资组核对，名称列与详情要相同。
export async function checkRelation(page: Page, previous: boolean) {
  await login(page);
  await openPage(page, 'personnel');
  const employee = button(page, '合成用工员');
  await employee.waitFor();
  if (previous) await previousDay(page);
  const type = previous ? '全职' : '兼职工';
  const group = previous ? '合成月薪组' : '合成兼职组';
  const row = page.locator('tr[rowid]').filter({ has: employee }).first();
  await expect(row.getByText(type, { exact: true })).toBeVisible();
  await expect(row).toContainText(group);
  await employee.click();
  await checkDailyDetail(page, previous, type, group);
}

// 不把当日工资或资料权限套用到之前的日期。
async function checkDailyDetail(
  page: Page,
  previous: boolean,
  type: string,
  group: string,
) {
  const drawer = page.getByRole('dialog').last();
  await expect(drawer.getByText(type, { exact: true })).toBeVisible();
  await expect(drawer).toContainText(group);
  // 看以前的日期要另有历史工资权，只有按日对照环境给了经办人。
  await (previous && process.env.PER_CHECK_DAYS !== '1'
    ? expect(drawer.getByText('工资金额', { exact: true })).toHaveCount(0)
    : salaryShown(drawer, '6,300.00 元/月'));
  await shot(page, `44-用工按日回查-${type}`);
}

// 按名册上显示的公司日回看变更前一天，等当天查询响应再读取。
export async function previousDay(page: Page) {
  const date = page.locator('.ant-picker:visible input').first();
  await expect(date).toHaveValue(/^\d{4}-\d\d-\d\d$/);
  const before = shift(await date.inputValue(), -1);
  await fillDay(page, before);
  const loaded = page.waitForResponse(
    (response) =>
      response.url().endsWith('/enterprise-personnel-daily/list') &&
      response.request().postDataJSON()?.day === before,
  );
  await button(page, '搜索').click();
  const response = await loaded;
  expect(response.status()).toBe(200);
}
