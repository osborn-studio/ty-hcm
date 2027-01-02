// 0018 · 真实模板和浏览器上传，所有资料只存在于本轮隔离环境。
import type { Browser, Page } from '@playwright/test';

import { Buffer } from 'node:buffer';
import { execFileSync } from 'node:child_process';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';
import { reveal, salaryShown } from './personnel/masked';
import { rehire } from './personnel/rehire';

desktop();
test.skip(process.env.PER_INTAKE_FIXTURE !== '1', '需启用导入和受阻样本');

// 打开下载的工作表，断言只比较列名和脱敏结果，不输出表格内容。
async function readSheet(page: Page, action: string) {
  const file = page.waitForEvent('download');
  await button(page, action).click();
  const saved = await file;
  expect(saved.suggestedFilename()).toMatch(/\.xlsx$/);
  const path = await saved.path();
  return execFileSync('unzip', ['-p', path, 'xl/worksheets/sheet1.xml'], {
    encoding: 'utf8',
  });
}

// 独立脚本在临时目录生成由本次正式模板签发的两种名单。
async function upload(page: Page, name: string) {
  const root = process.env.PER_RUN;
  if (!root) throw new Error('缺少独立运行目录');
  await page.locator('input[type=file]').setInputFiles(join(root, 'tmp', name));
}

// 在经办页核对四步和新员工模板。
async function download(page: Page) {
  await button(page, '批量导入').click();
  await expect(button(page, '下载模板')).toBeEnabled();
  await page.getByRole('spinbutton').fill('2');
  await shot(page, '20-template');
  const template = await readSheet(page, '下载模板');
  expect(/入职登记号.*登录账号.*工资金额.*没有试用期/s.test(template)).toBe(
    true,
  );
  expect(/手机号|银行卡号|证件号码/.test(template)).toBe(false);
  await expect(
    page.locator('button').filter({ hasText: '点击或把文件拖到这里' }),
  ).toBeVisible();
  await shot(page, '20-upload');
}

// 一份有效登记，一份缺工资金额，只能给前一人发单。
test('图19、20 批量导入仅发出通过检查的登记', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await download(page);
  await upload(page, 'hire.xlsx');
  await expect(button(page, '先导入可以的 1 人')).toBeEnabled();
  await shot(page, '19');
  await verifyReport(page);
  await confirmBatch(page);
  await expect(
    page.getByText('合成导入员', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.getByText('合成待改员', { exact: true })).toHaveCount(0);
});

// 对照首次上传期限和脱敏问题清单。
async function verifyReport(page: Page) {
  await expect(page.getByText(/文件和检查结果截止时间为/)).toHaveText(
    /截止时间为 \d{4}-\d{2}-\d{2} \d{2}:\d{2}，/,
  );
  const report = await readSheet(page, '下载问题清单');
  expect(/原因.*改法.*>3<.*>9</s.test(report)).toBe(true);
  expect(report.includes('合成待改员')).toBe(false);
}

// 确认后应识别待填写回执，允许跳转查看本次已发出的单。
async function confirmBatch(page: Page) {
  await button(page, '先导入可以的 1 人').click();
  await shot(page, '20-confirm');
  await button(page, '确定导入').click();
  await expect(page.getByText('已导入 1 人')).toBeVisible();
  await shot(page, '20-done');
  await button(page, '去看等员工的').click();
  await expect(page.getByText('待填写', { exact: true }).first()).toBeVisible();
}

// 原工作保留在历史中，重新入职只发单。
test('图21 重新入职沿用原档案发单', async ({ page }) => {
  await rehire(page, '合成甲公司');
});

// 经办人下载模板、上传并送核。
async function sendOpening(page: Page) {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '录入在职员工').click();
  await expect(button(page, '下载模板')).toBeEnabled();
  await shot(page, '35-template');
  const template = await readSheet(page, '下载模板');
  expect(/证件号码.*原工号.*银行卡号.*没有试用期/s.test(template)).toBe(true);
  // 单行预检成功后须进入独立待核。
  await upload(page, 'opening.xlsx');
  await expect(button(page, '把 1 人交给另一位 HR 核对')).toBeEnabled();
  await shot(page, '35-preview');
  await button(page, '把 1 人交给另一位 HR 核对').click();
  await expect(page.getByText(/已送交 1 人/)).toBeVisible();
}

// 独立核对人核准一名在职员工。
async function reviewOpening(page: Page) {
  await login(page, 'independent_checker');
  await openPage(page, 'workbench/pending');
  await button(page, '核对在职员工名单').click();
  await button(page, '查看').click();
  await expect(page.getByText('合成录入员', { exact: true })).toBeVisible();
  await page.getByRole('radio', { name: '无误' }).check();
  await shot(page, '35-check');
  // 第一次选择不落档，二次确认才办理入册。
  await button(page, '确认 1 人进入花名册').click();
  await expect(page.getByText(/让 1 人进入花名册吗/)).toBeVisible();
  await shot(page, '35-confirm');
  const review = responseFor(page, 'enterprise-personnel-opening/review');
  await button(page, '确定').click();
  const { state } = await review;
  expect(state).toBe('APPLIED');
  await expect(page.getByText(/让 1 人进入花名册吗/)).toHaveCount(0);
}

// 与提交人分开会话，核准后即关闭核对账号。
async function independentReview(browser: Browser) {
  const checker = await browser.newPage({
    locale: 'zh-CN',
    timezoneId: 'UTC',
    viewport: { height: 1080, width: 1440 },
  });
  try {
    await reviewOpening(checker);
  } finally {
    await checker.close();
  }
}

// 送核前后由原经办人核对当日名册。
test('图35 录入在职员工须交另一位 HR 核对', async ({ browser, page }) => {
  await sendOpening(page);
  await page.reload();
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(button(page, '合成录入员')).toHaveCount(0);
  await independentReview(browser);
});

// 人多的名单超过普通请求的 64 KB，要从页面选文件一直走到后端检查完。
test('图35 一千人的在职名单能上传检查', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '录入在职员工').click();
  await expect(button(page, '下载模板')).toBeEnabled();
  const request = page.waitForRequest((r) =>
    r.url().endsWith('/enterprise-personnel-opening/preview'),
  );
  const reply = responseFor(page, 'enterprise-personnel-opening/preview');
  await upload(page, 'opening-many.xlsx');
  const sent = await request;
  expect(sent.postData()?.length).toBeGreaterThan(65_536);
  const { total } = await reply;
  expect(total).toBe(1000);
  await expect(
    page.getByText('1000 人', { exact: true }).first(),
  ).toBeVisible();
  await shot(page, '35-many');
});

// 名册与详情必须从持久化结果重新加载，原工号保留前导零。
test('核查在职员工 录入后详情', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await button(page, '合成录入员').click();
  await expect(page.getByText('员工详情', { exact: true })).toBeVisible();
  await expect(
    page.getByText('2020-01-03', { exact: true }).last(),
  ).toBeVisible();
  await salaryShown(page, '6,800.00 元/月');
  await expect(page.getByText('合成银行', { exact: true })).toBeVisible();
  // 只比较合成值，失败也不输出卡号或页面正文。
  const card = await reveal(page, '银行卡号');
  expect(card === ['0000', '0000', '0002'].join('')).toBe(true);
  await shot(page, '35-detail');
  await expect(
    page.locator('header').filter({ hasText: '合成录入员' }),
  ).toContainText('0037');
});

// 经办人按目的读取页面，检查测试不会越过当前授权。
async function responseFor(page: Page, endpoint: string) {
  const response = await page.waitForResponse((r) =>
    r.url().endsWith(`/admin/v1/${endpoint}`),
  );
  expect(response.status()).toBe(200);
  return response.json();
}

// 同名返聘单与原已离职的工作通过进度区分。
async function selectEntry(page: Page, name: string) {
  await openPage(page, 'personnel/entry');
  await expect(
    page.getByText('合成审批员', { exact: true }).first(),
  ).toBeVisible();
  await page
    .getByRole('button', { name: /^等员工\s*\d+$/ })
    .first()
    .click();
  await page.locator('input.ant-input').first().fill(name);
  await button(page, '搜索').click();
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  await expect(button(page, '查看')).toHaveCount(1);
}

// 按经办用途回读进度和办理记录，未获权的安排不留空标题。
async function checkEntry(page: Page, name: string) {
  await selectEntry(page, name);
  const detail = responseFor(page, 'enterprise-personnel-verify/read');
  await button(page, '查看').click();
  const { arrangement, names, records, stage } = await detail;
  expect(stage).toBe('FILL');
  await expect(
    page.getByRole('heading', { exact: true, level: 1, name: `${name}入职` }),
  ).toBeVisible();
  await shot(page, name === '合成返聘员' ? '21-detail' : '19-detail');
  expect(records?.length ?? 0).toBeGreaterThan(0);
  await expect(page.getByText('办理记录', { exact: true })).toBeVisible();
  await expect(
    page.getByText('发起入职', { exact: true }).last(),
  ).toBeVisible();
  await expect(page.getByText('待填写', { exact: true }).last()).toBeVisible();

  const terms = page.getByText('用工安排', { exact: true });
  await (arrangement?.date || names?.company
    ? expect(terms).toBeVisible()
    : expect(terms).toHaveCount(0));
}

// 获准改安排时仅查看本次新工资和配置，不保存改动。
async function checkTerms(page: Page, name: string) {
  await selectEntry(page, name);
  await button(page, '改用工安排').click();
  await expect(page.locator('#entry-amount')).toHaveValue(/^6250(?:\.00)?$/);
  await expect(page.locator('#entry-start')).toHaveValue(/^\d{4}-\d{2}-\d{2}$/);
  for (const [field, label] of [
    ['store', '一店'],
    ['position', '合成店员'],
  ] as const) {
    await expect(
      page
        .locator('.ant-select-selector')
        .filter({ has: page.locator(`#entry-${field}`) }),
    ).toContainText(label);
  }
}

// 等员工填写的单据仍在入职列表，不计入在职或已送审待入职。
test('核查花名册 待填写尚未入册', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  await expect(page.getByText(/合成导入员|合成返聘员/)).toHaveCount(0);
  await page.getByText('待入职', { exact: true }).first().click();
  await expect(
    page.getByText('合成审批员', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.getByText(/合成导入员|合成返聘员/)).toHaveCount(0);
  await page.getByText('已离职', { exact: true }).first().click();
  await button(page, '合成返聘员').click();
  await expect(
    page.locator('header').filter({ hasText: '合成返聘员' }),
  ).toContainText('ST00001');
  await shot(page, '21-former');
});

// 新会话分别验证查看和改安排的实际权限，不能用发单时的表单回显代替。
for (const name of ['合成导入员', '合成返聘员']) {
  test(`核查入职单 ${name}`, async ({ page }) => {
    await login(page);
    await checkEntry(page, name);
  });
  test(`核查安排 ${name}`, async ({ page }) => {
    await login(page);
    await checkTerms(page, name);
  });
}
// 只使用合成内容，损坏的容器在浏览器中直接拒收。
async function invalidFile(page: Page) {
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '批量导入').click();
  await button(page, '已有模板，上传文件').click();
  await page.locator('input[type=file]').setInputFiles({
    buffer: Buffer.from('无效工作簿'),
    mimeType:
      'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    name: '无效.xlsx',
  });
}

// 无效工作簿不能按网络中断反复上传同一份坏文件。
test('图20 损坏的工作簿只允许重新选文件', async ({ page }) => {
  await invalidFile(page);
  await expect(page.getByText(/这个文件不能导入/).first()).toBeVisible();
  await shot(page, '20-invalid');
  await expect(
    page.getByText('这个文件不能导入', { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText('没有导入任何人。', { exact: true }),
  ).toBeVisible();
  await expect(button(page, '继续上传')).toHaveCount(0);
  await expect(button(page, '重新上传')).toBeEnabled();
  await button(page, '重新上传').click();
  await expect(
    page.locator('button').filter({ hasText: '点击或把文件拖到这里' }),
  ).toBeVisible();
  await expect(
    page.getByRole('alert').filter({ hasText: '这个文件不能导入' }),
  ).toHaveCount(0);
});

// 同一预发登记不得再次导入或重发填写通知。
test('图19 已受理的原登记重复上传只能查原单', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '批量导入').click();
  await button(page, '已有模板，上传文件').click();
  await upload(page, 'hire.xlsx');
  await expect(page.getByText(/已导入 1 人.*已受理，请查原单/)).toBeVisible();
  await expect(button(page, '先导入可以的 1 人')).toHaveCount(0);
  await expect(button(page, '确认导入')).toHaveCount(0);
  await shot(page, '19-repeat');
});

// 图 19、20 同一批原登记前八人先发，后两人补齐缺失金额再发。
for (const [file, count] of [
  ['first-ten.xlsx', 8],
  ['fixed-two.xlsx', 2],
] as const) {
  test(`分批导入十人-本次 ${count} 人`, async ({ page }) => {
    await login(page);
    await openPage(page, 'personnel/entry');
    await button(page, '批量导入').click();
    await button(page, '已有模板，上传文件').click();
    await upload(page, file);
    const action = count === 8 ? '先导入可以的 8 人' : '确认导入';
    await expect(button(page, action)).toBeEnabled();
    if (count === 8)
      await expect(page.getByText('有问题的 2 人').first()).toBeVisible();
    await shot(page, `19-分批-${count}`);
    await button(page, action).click();
    await button(page, '确定导入').click();
    await expect(page.getByText(`已导入 ${count} 人`)).toBeVisible();
    await button(page, '去看等员工的').click();
    await verifyBatch(page, count === 8 ? 8 : 10);
  });
}

// 从入职列表核对姓名和待填写状态，不以弹窗统计替代实际发出的单据。
async function verifyBatch(page: Page, count: number) {
  const rows = page.locator('tr[rowid]').filter({ hasText: '合成分批' });
  await expect(rows).toHaveCount(count);
  for (const name of [...'甲乙丙丁戊己庚辛壬癸'].slice(0, count)) {
    await expect(rows.filter({ hasText: `合成分批${name}` })).toContainText(
      '待填写',
    );
  }
  await shot(page, `20-分批-${count}`);
}
