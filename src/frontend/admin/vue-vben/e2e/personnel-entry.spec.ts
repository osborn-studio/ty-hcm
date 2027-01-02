// 0018 · 从平台登录进入真实发单页面，不替换路由和人员接口。
import type { Page, Response } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { fillSelf } from './personnel/applicant';
import {
  activate,
  button,
  choose,
  desktop,
  login,
  openPage,
  shot,
} from './personnel/browser';

desktop();
// 仅在第二轮的两份独立满编库中变更对照条件。
const exempt = process.env.PER_ROUND === 'exempt';
const full = process.env.PER_ROUND === 'full';
const supervisor = process.env.PER_ROUND === 'supervisor';

// 主线跨账号办理，每个步骤必须成功才能进入下一步。
test.describe.configure({ mode: 'serial' });

// 先检查发单资格和入口，再检查各阶段数据是否可读。
test('经办 HR 登录后可为一店发起员工入职', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await expect(button(page, '发起入职')).toBeVisible();
  await expect(
    page.getByText('合成核验员', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.locator('input.ant-input').first()).toBeVisible();
  const day = await page
    .getByText(/^\d{4}-\d{2}-\d{2}$/)
    .first()
    .innerText();
  await shot(page, '10');
  await button(page, '发起入职').click();
  await expect(page.locator('#entry-name')).toBeVisible();
  await shot(page, '11');
  await arrange(page, day);
  if (exempt) await exemption(page);
  await send(page);
  await activate();
});

// 按当前公司的有效日期选择岗位与工资组。
async function arrange(page: Page, day: string) {
  await page.locator('#entry-name').fill('合成新同事');
  await page.locator('#entry-login').fill('browser_joiner');
  await choose(page, 'company', '合成甲公司');
  await page.getByPlaceholder('请选择日期').first().click();
  await page.locator(`.ant-picker-cell-in-view[title="${day}"]`).click();
  await choose(page, 'store', '一店');
  await choose(page, 'position', '合成店员');
  await choose(page, 'employment', '全职');
  if (exempt || full)
    await expect(page.locator('input[value=EXEMPT]')).toHaveCount(0);
  if (exempt) {
    await choose(page, 'employment', '劳务');
    await page.getByRole('radio', { exact: true, name: '否' }).check();
  } else await page.locator('#entry-noProbation').check();
  await choose(page, 'payGroup');
  await page.locator('#entry-amount').fill('6300');
  await button(page, '核对本人账号').click();
}

// 免占必须填单独的原因。未填时不得出现确认页，也不能发出写请求。
async function exemption(page: Page) {
  const action = button(page, '发给员工填写');
  const reason = page.locator('#entry-exemptReason');
  await expect(reason).toBeVisible();
  await expect(reason).toHaveValue('');
  await expect(page.getByText(/开通账号|发起时一并开通/).first()).toBeVisible();
  let writes = 0;
  page.on('request', (r) => {
    if (r.url().endsWith('/drafts/issue')) writes++;
  });
  if (await action.isEnabled()) {
    await action.click();
    await expect(page.getByText(/请.*原因|必填/).first()).toBeVisible();
  }
  await expect(page.getByText('发给合成新同事填写吗？')).toHaveCount(0);
  expect(writes).toBe(0);
  await reason.fill('按人次独立计费的劳务，不占门店编制');
}

// 发起后必须实际收到后台回执才启动激活。
async function send(page: Page) {
  await expect(page.getByText(/开通账号|发起时一并开通/).first()).toBeVisible();
  await button(page, '发给员工填写').click();
  await expect(page.getByText('发给合成新同事填写吗？')).toBeVisible();
  const issue = page.waitForResponse((r) => r.url().endsWith('/drafts/issue'));
  await button(page, '确认').click();
  const response = await issue;
  expect(response.status()).toBe(200);
}

// 员工填写并上传两份独立合成材料。
test('员工本人填报', async ({ page }) => {
  await fillSelf(page);
});

// 通过姓名和动作共同定位，不使用单号。
function entryRow(page: Page) {
  return page.locator('tr.vxe-body--row').filter({ hasText: '合成新同事' });
}

// 原件显示后逐项作出核验结论。
async function verify(page: Page) {
  await page.getByRole('radio', { name: '没有过期' }).check();
  await page.getByRole('radio', { name: '已核实是本人的卡' }).check();
  const checks = page.getByRole('radio', { exact: true, name: '通过' });
  await expect(checks).toHaveCount(10);
  for (const check of await checks.all()) await check.check();
  const notes = page.locator('tr:has(input[value="pass"]) input.ant-input');
  for (const note of await notes.all()) await note.fill('已当面核对合成材料');
  await shot(page, '13-reviewed');
  await saveReview(page);
}

// 每通过一项都会回读，只取全部通过的最终版本。
async function allPassed(response: Response) {
  if (!response.url().endsWith('/enterprise-personnel-verify/read'))
    return false;
  const body = await response.json();
  const { items } = body.data ?? body;
  return (
    items?.length === 10 &&
    items.every((item: { state: string }) => item.state === 'PASSED')
  );
}

// 核验完成后的回读只取时区和核验时刻，逐项核对显示值。
async function saveReview(page: Page) {
  const [response] = await Promise.all([
    page.waitForResponse(allPassed, { timeout: 45_000 }),
    button(page, '保存核验结果').click(),
  ]);
  if (!full && !supervisor)
    await expect(button(page, '核验通过，提交审批')).toBeEnabled({
      timeout: 20_000,
    });
  const body = await response.json();
  const { zone, items } = body.data ?? body;
  expect(zone).toBeTruthy();
  await checkTimes(page, localTimes(items, zone));
  await shot(page, '13-saved');
}

// 用原单账套时区换算，不使用运行 Playwright 的机器时区。
function localTimes(items: { decidedAt: string }[], zone: string) {
  const format = new Intl.DateTimeFormat('sv-SE', {
    dateStyle: 'short',
    timeStyle: 'short',
    timeZone: zone,
  });
  return items.map((item) => format.format(new Date(item.decidedAt)));
}

// 只读时间列，服务端的项目顺序可与展示顺序不同。
function passedTimes(page: Page) {
  return page
    .locator('tbody td:last-child')
    .filter({ hasText: /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/ });
}

// 逐项比较显示的时刻，不依赖项目顺序。
async function checkTimes(page: Page, times: string[]) {
  const cells = passedTimes(page);
  await expect(cells).toHaveCount(10);
  const displayed = await cells.allTextContents();
  expect(displayed.toSorted()).toEqual(times.toSorted());
}

// 等待审批中详情回读完毕，再返回入职列表核对同一张单。
async function submitForApproval(page: Page) {
  await button(page, '核验通过，提交审批').click();
  await button(page, '确定提交').click();
  await page.waitForLoadState('networkidle');
  // 送审后回读详情，待审批及撤回入口均须刷新。
  await expect(
    page.locator('header').getByText('审批中', { exact: true }),
  ).toBeVisible({ timeout: 20_000 });
  await expect(button(page, '撤回审批')).toBeVisible({ timeout: 20_000 });
  await shot(page, '13-submitted');
  await page.getByText('返回员工入职').click();
  await expect(entryRow(page)).toContainText('审批中');
}

// 只记录原件请求的状态，保存成功也不能掩盖中间版本的读取错误。
function trackMaterials(page: Page) {
  const failures: number[] = [];
  page.on('response', (r) => {
    if (!r.ok() && r.url().includes('/enterprise-personnel-verify/material/'))
      failures.push(r.status());
  });
  return failures;
}

// 将员工提交的这张入职单交给独立审批人。
test('新同事逐项核验送审', async ({ page }) => {
  const errors = trackMaterials(page);
  await login(page);
  await openPage(page, 'personnel/entry');
  await entryRow(page)
    .getByRole('button', { name: /^核\s*验$/ })
    .click();
  await expect(page.getByText('核验结果', { exact: true })).toBeVisible();
  await expect(page.getByText('请先保存核验结果')).toBeVisible();
  await expect(page.getByText(/没有符合条件的审批人/)).toHaveCount(0);
  await shot(page, '13-main');
  await verify(page);
  await (full ? blockedByQuota(page) : submitForApproval(page));
  expect(errors).toEqual([]);
});

// 已核通过十项，仍无名额。重新进入同一张单才能确认资格尚未恢复。
async function blockedByQuota(page: Page) {
  await page.getByText('返回员工入职').click();
  await expect(entryRow(page)).toContainText('待核验');
  await entryRow(page)
    .getByRole('button', { name: /^核\s*验$/ })
    .click();
  // 十项核验结果都要保留，每项仍有核验时间，没有重新变成待核验。
  await expect(
    page.getByRole('heading', { name: '已通过的项目' }),
  ).toBeVisible();
  await expect(passedTimes(page)).toHaveCount(10);
  await expect(page.getByText(/编制|名额/).first()).toBeVisible();
  await expect(button(page, '核验通过，提交审批')).toBeDisabled();
  await expect(button(page, '撤回审批')).toHaveCount(0);
}

// 只能由独立审批人对这张新单确认同意。
test('新同事独立审批', async ({ page }) => {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  // 工作台操作列独立固定，先按员工姓名查询，确保只对这一位审批。
  await page.getByPlaceholder('请输入姓名或工号').fill('合成新同事');
  await button(page, '搜索').click();
  await expect(button(page, '处理')).toHaveCount(1);
  await expect(entryRow(page)).toContainText('合成新同事');
  await button(page, '处理').click();
  await expect(button(page, '同意')).toBeEnabled();
  await expect(page.getByText('本人已提交', { exact: true })).toBeVisible();
  await expect(page.getByText('6300.00 元/月', { exact: true })).toBeVisible();
  await shot(page, '24-main');
  await expect(
    page.getByText('合成新同事', { exact: true }).last(),
  ).toBeVisible();
  await button(page, '同意').click();
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
  await expect(entryRow(page)).toHaveCount(0);
});

// 暂缓实际发送，不替换回执响应。
async function pauseRequest(page: Page, endpoint: string) {
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(endpoint, async (route) => {
    await held;
    await route.continue();
  });
  return release;
}

// 先让证件真正展示，回执还在途中时不允许报到。
async function holdDisplay(page: Page) {
  const endpoint = '**/enterprise-personnel-verify/material/shown';
  const release = await pauseRequest(page, endpoint);
  const request = page.waitForRequest(endpoint);
  return async () => {
    try {
      await request;
      await expect(button(page, '已到岗')).toBeDisabled();
    } finally {
      release();
    }
    const response = await page.waitForResponse(endpoint);
    expect(response.status()).toBe(200);
  };
}

// 原经办 HR 查验本人与证件后登记当日出勤。
test('新同事确认到岗并进入花名册', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  const acknowledge = await holdDisplay(page);
  await entryRow(page).getByRole('button', { name: '确认到岗' }).click();
  await expect(page.getByText('实际到岗日期')).toBeVisible();
  await page
    .locator('[role=dialog]:visible input.ant-input:visible')
    .fill('31');
  await page.getByRole('checkbox', { name: /本人、证件/ }).check();
  await acknowledge();
  await shot(page, '18-main');
  await button(page, '已到岗').click();
  await expect(page.getByRole('heading', { name: '已入职' })).toBeVisible();
  await button(page, '返回').click();
  await expect(entryRow(page)).toContainText('已入职');
  await checkRoster(page);
});

// 正式入职后核对公司、门店、岗位及带有前导零的新工号。
async function checkRoster(page: Page) {
  await openPage(page, 'personnel');
  await expect(entryRow(page)).toContainText('合成甲公司');
  await expect(entryRow(page)).toContainText('一店');
  await expect(entryRow(page)).toContainText('合成店员');
  await expect(
    entryRow(page).getByText('ST00001', { exact: true }),
  ).toBeVisible();
  await expect(entryRow(page)).toContainText('合成月薪组');
  if (exempt) await expect(entryRow(page)).toContainText('劳务');
  await shot(page, '33-main');
}

// 与正常新单相同的十项全部通过时，待选上级的导入单仍须明确提示补选，且不能送审。
test('R2 P57 导入待选上级不能送审', async ({ page }) => {
  test.skip(!supervisor);
  await login(page);
  await openPage(page, 'personnel/entry');
  const record = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成多选员' });
  await expect(record).toHaveCount(1);
  await record.getByRole('button', { name: /核\s*验/ }).click();
  await verify(page);
  await expect(
    page.getByText(/请先在用工安排中补选上级，再提交审批/).first(),
  ).toBeVisible();
  await expect(
    page.getByRole('button', { disabled: false, name: '核验通过，提交审批' }),
  ).toHaveCount(0);
  await expect(button(page, '撤回审批')).toHaveCount(0);
});
