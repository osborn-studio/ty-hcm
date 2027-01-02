// 0018 补充入职分支。仅在本轮的本机合成账套运行。
import type { Locator, Page } from '@playwright/test';

import { readFile, unlink, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  applicant,
  button,
  desktop,
  login,
  openPage,
  shot,
} from './personnel/browser';
import { rehire, review } from './personnel/rehire';
import { pick } from './personnel/retest';

desktop();
test.skip(process.env.PER_BRANCH_FIXTURE !== '1', '仅在入职分支隔离环境运行');

// 经办按姓名回读原单，避免用行号定位同进度单据。
async function entry(page: Page, name: string) {
  await openPage(page, 'personnel/entry');
  await expect(
    page.getByText('合成核验员', { exact: true }).first(),
  ).toBeVisible();
  const field = page.locator('input.ant-input').first();
  await field.fill(name);
  await button(page, '搜索').click();
  await page.waitForLoadState('networkidle');
  await shot(page, `branch-${name}`);
  const row = page.locator('tr.vxe-body--row').filter({ hasText: name });
  await expect(row).toHaveCount(1);
  return row;
}

// 发单后首次打开以及整页刷新，称呼不依赖浏览器填写历史。
test('补图03 本人未填时不显示姓名，保存后显示本人姓名', async ({ page }) => {
  await login(page, await applicant());
  await expect(button(page, '去填写')).toBeVisible();
  await shot(page, '03-before-fill');
  await expect(page.getByRole('heading', { name: /^欢迎加入/ })).toBeVisible();
  await button(page, '去填写').click();
  await expect(page.locator('#entry-name')).toBeEmpty();
  await page.locator('#entry-name').fill('合成填报员');
  const saved = page.waitForResponse((r) => r.url().endsWith('/my-entry/save'));
  await button(page, '保存').click();
  const response = await saved;
  expect(response.status()).toBe(200);
  const title = page.getByRole('heading', { name: /^合成填报员，欢迎加入/ });
  await page.reload();
  await expect(title).toBeVisible();
  await shot(page, '03-saved');
});

// 原单时间必须按本次账套时区从服务回执换算到分钟。
test('补图10 入职单详情按公司时间显示办理记录', async ({ page }) => {
  await login(page);
  await entry(page, '合成填报员');
  const result = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-verify/read'),
  );
  await button(page, '查看').click();
  const response = await result;
  const { records, zone } = await response.json();
  await expect(page.getByText('办理记录', { exact: true })).toBeVisible();
  await shot(page, '10-clock');
  expect(zone).toBe('Asia/Shanghai');
  const expected = clock(records[0].at, zone);
  await expect(page.getByText(expected, { exact: true }).last()).toBeVisible();
});

// 与浏览器本地时区无关，直接取目标公司的分钟。
function clock(at: string, zone: string) {
  const time = new Intl.DateTimeFormat('sv-SE', {
    dateStyle: 'short',
    timeStyle: 'short',
    timeZone: zone,
  });
  return time.format(new Date(at));
}

// 已办记录使用真实审批过的独立审核人。
test('补图28 有记录的我已办理', async ({ page }) => {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/handled');
  await expect(page.getByText('处理日期', { exact: true })).toBeVisible();
  await page.waitForLoadState('networkidle');
  await shot(page, '28-handled');
  await expect(
    page.locator('tr.vxe-body--row').filter({ hasText: '合成报到员' }),
  ).toContainText('同意');
});

// 为没有在办单据的范围单独设置权限，避免影响其他门店。
async function independentScope(page: Page) {
  await login(page);
  await openPage(page, 'roles/personnel-fields');
  await page.waitForLoadState('networkidle');
  const store = page.waitForResponse(
    (r) =>
      r.url().endsWith('/enterprise-personnel-fields/read') &&
      r.request().postDataJSON().orgId,
  );
  await button(page, '合成甲公司').click();
  const response = await store;
  expect(response.status()).toBe(200);
  await expect(page.getByRole('radio', { name: '沿用公司设置' })).toBeChecked();
  await page.getByText('单独设置', { exact: true }).first().click();
  await expect(page.getByRole('radio', { name: '单独设置' })).toBeChecked();
  const scope = page.getByRole('button', { name: /合成甲公司.*单独设置/ });
  await expect(scope).toBeVisible();
}

// 依据本次设置的原因识别唯一历史行。
async function changePermission(page: Page) {
  const view = page
    .locator('tr')
    .filter({ hasText: '未入职的原因' })
    .locator('td')
    .nth(2)
    .getByRole('checkbox')
    .first();
  await expect(view).toBeChecked();
  await view.uncheck();
  await button(page, '查看改动并保存').click();
  await page.waitForLoadState('networkidle');
  await shot(page, '54-check');
  await page.locator('#field-change-reason').fill('门店不再查看未入职的原因');
  await button(page, '确认保存').click();
  await expect(page.locator('#field-change-reason')).toHaveCount(0);
}

// 资料负责人仅核对授权范围内的历史。
test('补图54 资料权限修改记录有明细', async ({ page }) => {
  await independentScope(page);
  await changePermission(page);
  await page.getByText('修改记录', { exact: true }).first().click();
  await expect(page.getByText('修改人', { exact: true }).first()).toBeVisible();
  await page.waitForLoadState('networkidle');
  await shot(page, '54-log');
  // 修改记录是时间线，一次修改一条。
  const change = page
    .locator('ol > li:visible')
    .filter({ hasText: '门店不再查看未入职的原因' });
  await expect(change).toHaveCount(1);
  for (const text of [
    '门店经办人',
    '门店负责人',
    '未入职的原因',
    '能看',
    '不显示',
  ])
    await expect(change).toContainText(text);
});

// 逐格计算文字实际占用的行数，避免按字符数推测列宽。
async function wrappedCells(cells: Locator) {
  return cells.evaluateAll((nodes) =>
    nodes.flatMap((cell) => {
      const range = document.createRange();
      range.selectNodeContents(cell);
      return new Set([...range.getClientRects()].map((box) => box.top)).size > 1
        ? [cell.textContent]
        : [];
    }),
  );
}

// 已有真实记录时，桌面上修改时间和每一处改动都应一行读完。
test('补图54 修改时间和改动内容不折行', async ({ page }) => {
  await login(page);
  await openPage(page, 'roles/personnel-fields');
  await button(page, '合成甲公司').click();
  await page.getByText('修改记录', { exact: true }).first().click();
  const change = page
    .locator('ol > li:visible')
    .filter({ hasText: '门店不再查看未入职的原因' });
  await expect(change).toHaveCount(1);
  // 一条记录一个时间，这次只改了一处。
  const lines = change.locator('time, ul > li');
  await expect(lines).toHaveCount(2);
  const wrapped = await wrappedCells(lines);
  await shot(page, '54-columns');
  expect(wrapped).toEqual([]);
});

// 只允许本次本机验收进程切换营业条件，写入的文件不含个人信息。
function local(name: string) {
  const root = process.env.PER_RUN;
  if (!root?.startsWith('/tmp/per0018.')) throw new Error('缺少本轮运行目录');
  return join(root, name);
}

// 实际编制先落库再回读，仅传回本单分配状态计数。
async function seats(
  index: number,
  held: number,
  released: number,
  from?: string,
) {
  await writeFile(local('read-seats'), '', { flag: 'wx' });
  const result = local('seats');
  await expect
    .poll(() => readFile(result, 'utf8').catch(() => ''))
    .not.toBe('');
  const counts = JSON.parse(await readFile(result, 'utf8'))[index];
  await unlink(result);
  expect(counts.HELD ?? 0).toBe(held);
  expect(counts.RELEASED ?? 0).toBe(released);
  expect(counts.USED ?? 0).toBe(0);
  if (from) expect(counts[from]).toBe(held);
}

// 验证在职、待入职名单的实际查询结果。
async function roster(page: Page, name: string, pending: boolean) {
  await openPage(page, 'personnel');
  await page.reload();
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(page.getByText(name, { exact: true })).toHaveCount(0);
  await page.getByText('待入职', { exact: true }).first().click();
  const sentinel = name === '合成终止员' ? '合成审批员' : '合成终止员';
  await expect(page.getByText(sentinel, { exact: true }).first()).toBeVisible();
  await page.waitForLoadState('networkidle');
  await shot(page, `pending-${name}`);
  const match = page.getByText(name, { exact: true });
  await (pending
    ? expect(match.first()).toBeVisible()
    : expect(match).toHaveCount(0));
}

// 退回时释放预占，原经办修改后重新送审。
test('分支退回 独立审批人退回', async ({ page }) => {
  await seats(2, 1, 0);
  await review(page, '合成审批员');
  await button(page, '退回').click();
  await page.locator('textarea:visible').fill('请按已核准的工资标准调整金额');
  await shot(page, '26-reject');
  await button(page, '退回给经办人').click();
  await expect(button(page, '处理')).toHaveCount(0);
  await seats(2, 0, 1);
});

// 仅在本组进程内对照签署事实，不保留原件、个人资料或整份响应。
interface Review {
  decidedAt: string; // 原核验时间
  generation: number; // 依据代次
  item: string; // 核验项
  manual: boolean; // 人工核验标记
  reviewer: string; // 原核验人
  state: string; // 核验结论
}

// 改工资不改变十项资料的依据，按项目名对照，排除漏项和重复项。
function signatures(items: Review[]) {
  expect(items).toHaveLength(10);
  const records = new Map<string, Omit<Review, 'item'>>();
  for (const row of items) {
    const { decidedAt, generation, item, manual, reviewer, state } = row;
    expect(item).toBeTruthy();
    expect(state, item).toBe('PASSED');
    expect(generation, item).toBeGreaterThan(0);
    expect(manual, item).toBe(true);
    expect(reviewer, item).toBeTruthy();
    expect(decidedAt, item).toBeTruthy();
    records.set(item, { decidedAt, generation, manual, reviewer, state });
  }
  expect(records.size).toBe(10);
  return records;
}

// 退回和本人确认后都由原经办打开核验页，逐项检查已通过的展示。
async function reviewed(page: Page) {
  const result = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-verify/read'),
  );
  await button(page, '核验').click();
  const response = await result;
  expect(response.status()).toBe(200);
  const view = await response.json();
  expect(view.target.caseId).toBeTruthy();
  const records = signatures(view.items);
  const passed = page
    .getByRole('heading', { name: '已通过的项目' })
    .locator('..');
  await expect(passed.locator('tbody tr')).toHaveCount(10);
  return { caseId: view.target.caseId, records };
}

let original: Awaited<ReturnType<typeof reviewed>>; // 退回后改工资前的原单签署

// 只修改新单工资，保存后核实旧预留没有复活。
test('分支修改 退回入职单改工资', async ({ page }) => {
  await login(page);
  const row = await entry(page, '合成审批员');
  await shot(page, '10-returned');
  await expect(row).toContainText('审批退回');
  original = await reviewed(page);
  await page.getByText('返回员工入职').click();
  await roster(page, '合成审批员', false);
  await entry(page, '合成审批员');
  await button(page, '改用工安排').click();
  await page.locator('#entry-amount').fill('6500');
  await button(page, '确认修改').click();
  await shot(page, '11-update');
  await button(page, '确认').click();
  await expect(page.locator('#entry-amount')).toHaveCount(0);
  await seats(2, 0, 1);
});

// 原审批退回后修改安排必须再由本人确认。
test('分支补交 由本人确认新安排', async ({ page }) => {
  await login(page, await readFile(local('reconfirm'), 'utf8'));
  await expect(page.getByText(/6500|6,500/).first()).toBeVisible();
  await shot(page, '03-confirm');
  const confirmations = page.getByRole('checkbox', { name: /确认无误/ });
  for (const field of await confirmations.all()) await field.check();
  await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  await button(page, '提交补交内容').click();
  await button(page, '确定提交').click();
  await expect(page.getByText('HR 正在核对你的资料')).toBeVisible();
  await seats(2, 0, 1);
});

// 再次送审只占用本单的一份编制。
test('分支再送审 修改后重新提交', async ({ page }) => {
  await login(page);
  await entry(page, '合成审批员');
  expect(await reviewed(page)).toEqual(original);
  // 本人已确认新工资，原核验项不重复办理。
  await expect(button(page, '核验通过，提交审批')).toBeEnabled();
  await shot(page, '15-recheck');
  await button(page, '核验通过，提交审批').click();
  await button(page, '确定提交').click();
  await expect(button(page, '撤回审批')).toBeVisible();
  await seats(2, 1, 1);
  await roster(page, '合成审批员', true);
  await expect(await entry(page, '合成审批员')).toContainText('审批中');
});

// 由有权看新工资的独立审批人核对已重新送审的安排。
test('分支审批回查 重新送审使用新工资', async ({ page }) => {
  await review(page, '合成审批员');
  await expect(page.getByText('6500.00 元/月', { exact: true })).toBeVisible();
  await shot(page, '24-recheck');
});

// 一位到岗确认人核实未到，不需要第二次审批。
test('分支确认未入职 退还原预占', async ({ page }) => {
  await login(page);
  await seats(3, 1, 0);
  await roster(page, '合成报到员', true);
  await entry(page, '合成报到员');
  await button(page, '确认到岗').click();
  await button(page, '未入职').click();
  await page
    .locator('textarea:visible')
    .fill('已向本人和当班负责人核实，未到店也未出勤');
  await shot(page, '18-absent');
  await button(page, '确认未入职').click();
  await expect(page.locator('textarea:visible')).toHaveCount(0);
  await shot(page, '18-absent-done');
  await page.reload();
  await expect(await entry(page, '合成报到员')).toContainText('已取消');
  await seats(3, 0, 1);
  await roster(page, '合成报到员', false);
});

// 从原单的公司日期选择下一天，不使用机器当天。
async function newDay(page: Page) {
  const row = await entry(page, '合成改期员');
  const text = await row.innerText();
  const day = text.match(/\d{4}-\d{2}-\d{2}/)?.[0];
  if (!day) throw new Error('原入职日期不可见');
  await writeFile(local('old-day'), day);
  const next = new Date(day);
  next.setUTCDate(next.getUTCDate() + 1);
  return next.toISOString().slice(0, 10);
}

// 日历展开时第一次按 Esc 只收日历，填写窗口还在。
async function calendarFirst(page: Page) {
  const calendar = page.locator('.ant-picker-dropdown:visible');
  const input = page.locator('[role=dialog]:visible .ant-picker input');
  await input.first().click();
  await expect(calendar).toHaveCount(1);
  await page.keyboard.press('Escape');
  await expect(calendar).toHaveCount(0);
  await expect(input.first()).toBeVisible();
}

// 按原日期核对预览。
async function previewDay(page: Page) {
  await login(page);
  await seats(4, 1, 0);
  const next = await newDay(page);
  await button(page, '申请改入职日期').click();
  await page.waitForLoadState('networkidle');
  await shot(page, '18-date-entry');
  await calendarFirst(page);
  await pick(page, next);
  await page.locator('textarea:visible').fill('本人和门店确认推迟一天报到');
  const preview = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-reschedule/preview'),
  );
  await button(page, '核对新日期').click();
  return { next, reply: await preview };
}

// 只有真实打开原件并得到回执后才确认有效期。
async function recheckDay(page: Page) {
  await expect(button(page, '核对新日期')).toBeEnabled();
  await page.waitForLoadState('networkidle');
  await shot(page, '18-new-day');
  await page.getByRole('button', { name: /身份.*面/ }).click();
  await expect(button(page, '放大')).toBeVisible();
  await page.keyboard.press('Escape');
  await page
    .locator('textarea:visible')
    .last()
    .fill('已核实合成证件在新报到日仍然有效');
  await button(page, '新日期仍有效').click();
}

// 经办人先预览改期，送审期间保留原单预占。
test('分支计划改期 推迟一天重新审批', async ({ page }) => {
  const { next, reply } = await previewDay(page);
  expect(reply.status()).toBe(200);
  const { action } = await reply.json();
  expect(action).toBe('CHECK_EXPIRY');
  await recheckDay(page);
  const read = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-reschedule/read'),
  );
  await button(page, '提交重新审批').click();
  const response = await read;
  const result = await response.json();
  expect(result.state).toBe('PENDING');
  await expect(page.getByText('审批中', { exact: true }).last()).toBeVisible();
  await expect(button(page, '返回')).toBeVisible();
  await shot(page, '18-after-day');
  await seats(4, 1, 0);
  await writeFile(local('new-day'), next);
});

// 多条待办时操作列由固定表格渲染，仍按目标行身份处理。
async function processDate(page: Page, row: Locator) {
  const key = await row.getAttribute('rowid');
  expect(key).toBeTruthy();
  await page
    .locator(`tr[rowid="${key}"]`)
    .getByRole('button', { name: /处\s*理/ })
    .last()
    .click();
}

// 独立审批同意后日期落到原单，等待新日期查验。
test('分支批准改期 独立审核确认', async ({ page }) => {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  const next = await readFile(local('new-day'), 'utf8');
  await page.waitForLoadState('networkidle');
  // P39 应可用姓名取回改期单，不能靠生效日猜员工。
  await page.getByPlaceholder('请输入姓名或工号').fill('合成改期员');
  await button(page, '搜索').click();
  await shot(page, '18-pending');
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '改入职日期' })
    .filter({ hasText: next });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('合成改期员');
  await processDate(page, row);
  await page.waitForLoadState('networkidle');
  await expect(page.getByText(next, { exact: true }).first()).toBeVisible();
  const date = page.locator('tr').filter({
    has: page.getByRole('rowheader', { exact: true, name: '入职日期' }),
  });
  await expect(date.locator('td')).toHaveText([
    await readFile(local('old-day'), 'utf8'),
    next,
  ]);
  await shot(page, '18-day-review');
  await button(page, '同意').click();
  await page.locator('.ant-popover:visible .ant-btn-primary').click();
  await expect(row).toHaveCount(0);
});

// 审批后原单仅有一个有效席位，仍不在在职名单。
test('分支回查改期 名册和编制', async ({ page }) => {
  await login(page);
  const next = await readFile(local('new-day'), 'utf8');
  await seats(4, 1, 1, next);
  const row = await entry(page, '合成改期员');
  await expect(row).toContainText('待到岗');
  await expect(row).toContainText(next);
  await roster(page, '合成改期员', true);
  const pending = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成改期员' });
  await expect(pending).toContainText(next);
  await expect(pending).toContainText('待到岗');
});

// 未送审原单可由经办人说明原因取消，不产生预留。
test('分支取消原单 未提交不占编制', async ({ page }) => {
  await login(page);
  await seats(0, 0, 0);
  await entry(page, '合成填报员');
  await button(page, '取消办理').click();
  await page.locator('textarea:visible').fill('本人已确认不再办理本次入职');
  await shot(page, '10-cancel');
  await button(page, '确定取消合成填报员的入职吗？').click();
  await expect(page.getByText('已取消', { exact: true }).first()).toBeVisible();
  await page.reload();
  await expect(await entry(page, '合成填报员')).toContainText('已取消');
  await seats(0, 0, 0);
  await roster(page, '合成填报员', false);
});

// 原甲公司工作保留，新乙公司发单后仍需本人填写。
test('分支跨公司返聘 新安排不覆盖原工作', async ({ page }) => {
  await rehire(page, '合成乙公司');
});

// 按本人和当前进度定位新单，排除原公司的历史单。
test('分支回读乙公司 重新发单后核对新公司', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await page
    .getByRole('button', { name: /^等员工\s*\d+$/ })
    .first()
    .click();
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成返聘员' })
    .filter({ hasText: '待填写' });
  await expect(row).toContainText('待填写');
  await row.getByRole('button', { name: /改用工安排/ }).click();
  await expect(page.locator('#entry-amount')).toHaveValue(/^6250(?:\.00)?$/);
  const company = page
    .locator('.ant-select-selector')
    .filter({ has: page.locator('#entry-company') });
  await expect(company).toContainText('合成乙公司');
  await shot(page, '21-company');
});

// 名册仍只保留旧工号的离职档案。
test('分支返聘回查 甲公司历史未覆盖', async ({ page }) => {
  await login(page);
  await roster(page, '合成返聘员', false);
  await page.getByText('已离职', { exact: true }).first().click();
  await button(page, '合成返聘员').click();
  await expect(
    page.locator('header').filter({ hasText: '合成返聘员' }),
  ).toContainText('ST00001');
  await expect(
    page.getByText('合成甲公司', { exact: true }).last(),
  ).toBeVisible();
  await shot(page, '21-history');
});

// 等其余正常报到和发单办完，才针对当天增加锁期。
test('分支真实锁期 提前报到无法办理', async () => {
  await seats(5, 1, 0);
  await writeFile(local('lock-day'), '', { flag: 'wx' });
  await expect
    .poll(() => readFile(local('locked'), 'utf8').catch(() => undefined), {
      timeout: 30_000,
    })
    .toBe('');
  await seats(5, 1, 0);
});

// 由从未参与原入职的独立处置人核实原单是否可终止。
async function inspectBlocked(page: Page) {
  await login(page, 'reviewer_resolver');
  await openPage(page, 'workbench/pending');
  await page.getByText('卡住的单据', { exact: false }).first().click();
  await page.getByPlaceholder('请输入姓名或工号').fill('合成终止员');
  await button(page, '搜索').click();
  await expect(
    page.getByText('合成终止员', { exact: true }).first(),
  ).toBeVisible();
  const reply = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/approvals/compare'),
  );
  await button(page, '处理').click();
  const response = await reply;
  const { comparison } = await response.json();
  expect(comparison.actions).toContain('TERMINATE');
  await expect(page.getByText('实际到岗日被锁').first()).toBeVisible();
  await shot(page, '31-terminate');
}

// 核实依据和客观原因均需填写，按正式回执核对原单失效。
test('分支独立终止 受锁原单退还席位', async ({ page }) => {
  await inspectBlocked(page);
  await button(page, '终止原入职').click();
  const modal = page.locator('.ant-modal:visible');
  const fields = modal.locator('textarea');
  await fields
    .first()
    .fill('员工实际到店日已锁定且确实无法解除，原计划日期不能继续办理');
  await fields.last().fill('已核对门店出勤交接和锁期记录，确认原单无法办理');
  await shot(page, '32-terminate');
  const change = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/approvals/change'),
  );
  await modal.getByRole('button', { name: '终止原入职' }).click();
  const response = await change;
  expect(response.status()).toBe(200);
  const { execution } = await response.json();
  expect(execution).toBe('TERMINATED');
  await expect(page.getByText('合成终止员', { exact: true })).toHaveCount(0);
  await seats(5, 0, 1);
});

// 结束只取消原单，不把当日出勤当成已经入职。
test('分支终止回查 入职单、待入职和在职', async ({ page }) => {
  await login(page);
  await expect(await entry(page, '合成终止员')).toContainText('已取消');
  await roster(page, '合成终止员', false);
});
