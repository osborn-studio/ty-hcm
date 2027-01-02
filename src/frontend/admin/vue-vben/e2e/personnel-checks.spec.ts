// 仅在补验隔离库中验证跨账号、交互及原行定位。
import type { Locator, Page } from '@playwright/test';

import { execFileSync } from 'node:child_process';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { enterProfile, input, upload } from './personnel/applicant';
import {
  applicant,
  button,
  desktop,
  login,
  openPage,
  shot,
} from './personnel/browser';
import { setTheme } from './shell.tools';

desktop();
// 两种账套均使用正式任职岗位，收权组会先取消唯一待填单。
const accessOnly = process.env.PER_CHECKS === 'access';
test.skip(
  process.env.PER_LIFECYCLE !== '1' ||
    (!accessOnly && process.env.PER_CHECKS !== '1'),
  '只在收尾联验独立账套运行',
);

// 同一个人按经办与门店两种授权分别打开。
async function roster(page: Page, user?: string) {
  await login(page, user);
  await openPage(page, 'personnel');
  await expect(button(page, '合成异动员')).toBeVisible();
  await page.waitForLoadState('networkidle');
  await page.evaluate(() => document.fonts.ready.then(() => true));
}

// 只返回有没有工资这一项，不输出原始资料。工资默认遮住，返回里不能有金额。
async function detail(page: Page) {
  const read = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-daily/detail'),
  );
  await button(page, '合成异动员').click();
  await expect(page.getByText('员工详情', { exact: true })).toBeVisible();
  const response = await read;
  expect(response.status()).toBe(200);
  const { items } = await response.json();
  expect(items.length).toBeGreaterThan(0);
  expect(items.some((row: object) => 'salary' in row)).toBe(false);
  return items.some(({ masked = {} }: { masked?: object }) => {
    return 'salary' in masked;
  });
}

test.describe('名册与补交', () => {
  test.skip(accessOnly, '收权组原单供取消办理使用');

  // 相同任职在经办人会话可见工资。
  test('资料授权 经办查看原工资', async ({ page }) => {
    await roster(page);
    await expect(detail(page)).resolves.toBe(true);
    await expect(page.getByText('工资金额', { exact: true })).toBeVisible();
  });

  test('资料授权 门店无工资权限整块省略', async ({ page }) => {
    await roster(page, 'reviewer_store');
    await shot(page, 'store-list');
    const pay = await detail(page);
    await shot(page, 'store-detail');
    expect(pay).toBe(false);
    await expect(page.getByText('工资金额', { exact: true })).toHaveCount(0);
    await expect(
      page.getByText('工资、银行卡和照片', { exact: true }),
    ).toHaveCount(0);
    await expect(
      page.getByRole('heading', { exact: true, name: '敏感资料' }),
    ).toHaveCount(0);
  });

  // 专号本人先提交，保留同一份原单供两项补交。
  test('双项补交 本人先申报', async ({ page }) => {
    await login(page, await applicant());
    await button(page, '去填写').click();
    await enterProfile(page, '合成填报员');
    await button(page, '下一步：上传照片和材料').click();
    await upload(page);
  });

  // 经办人给手机与银行卡号分别写明补交原因。
  async function askAgain(page: Page, field: string, note: string) {
    const row = page
      .locator('tr')
      .filter({ has: page.getByText(field, { exact: true }) })
      .filter({ has: page.locator('input[value=return]') });
    await row.getByRole('radio', { name: '退回' }).check();
    await row.locator('input.ant-input').fill(note);
  }
  test('双项补交 经办填写两项原因', async ({ page }) => {
    await login(page);
    await openPage(page, 'personnel/entry');
    const row = page
      .locator('tr.vxe-body--row')
      .filter({ hasText: '合成填报员' });
    await row.getByRole('button', { name: /核\s*验/ }).click();
    await expect(page.getByText('核验结果', { exact: true })).toBeVisible();
    await page.getByRole('radio', { exact: true, name: '已过期' }).check();
    await shot(page, 'return-fields');
    await askAgain(page, '手机号', '请再核对手机号');
    await askAgain(page, '银行卡号', '卡号照片反光，请核实卡号');
    await button(page, '退回本人补交 2 项').click();
    await button(page, '确定退回').click();
    await expect(row).toContainText('补交');
  });

  // 本人只可改退回的两项，已上传材料不重复提交。
  test('双项补交 只改两项并再提交', async ({ page }) => {
    await login(page, await applicant());
    await expect(page.getByText('要补交的 2 项')).toBeVisible();
    await shot(page, '07-return');
    await expect(
      page.getByText('卡号照片反光，请核实卡号').first(),
    ).toBeVisible();
    await expect(page.getByText('请再核对手机号').first()).toBeVisible();
    const inputs = page.locator('input[id^=entry-]:enabled:visible');
    expect(
      await inputs.evaluateAll((els) => els.map((e) => e.id).sort()),
    ).toEqual(['entry-bank.number', 'entry-phone']);
    await expect(page.locator('input[type=file]')).toHaveCount(0);
    await input(page, 'phone', '13900000078');
    await input(page, 'bank.number', '000012345758');
    await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
    await button(page, '提交补交内容').click();
    await button(page, '确定提交').click();
    await expect(page.getByText('HR 正在核对你的资料')).toBeVisible();
  });

  // 以公司日期为基准，在日历中选择前一天。
  async function pickYesterday(page: Page, field: Locator, day: string) {
    await field.click();
    const prior = new Date(`${day}T00:00:00Z`);
    prior.setUTCDate(prior.getUTCDate() - 1);
    await page
      .locator(
        `.ant-picker-cell[title="${prior.toISOString().slice(0, 10)}"]:visible`,
      )
      .first()
      .click();
    await button(page, '搜索').click();
  }

  // 先由服务端按公司日期列出五人，再查启用前一日的空名册。
  test('花名册默认当天且改日期同步人数与名单', async ({ page }) => {
    await roster(page);
    const field = page.locator('.ant-picker-input input:visible').first();
    const day = await field.inputValue();
    expect(day).toBe(
      new Date().toLocaleDateString('sv-SE', { timeZone: 'Asia/Shanghai' }),
    );
    await expect(page.getByText('在职 5 人', { exact: true })).toBeVisible();
    await pickYesterday(page, field, day);
    await expect(page.getByText('在职 0 人', { exact: true })).toBeVisible();
    await expect(button(page, '合成上级')).toHaveCount(0);
    await expect(button(page, '合成异动员')).toHaveCount(0);
    await shot(page, '33-prior');
  });

  // 固定列和底栏须在桌面宽度内，页内可滚动的表格不扩大整页。
  async function layout(page: Page, width: number, theme: 'dark' | 'light') {
    await page.setViewportSize({ height: 960, width });
    const html = page.locator('html');
    await setTheme(page, theme);
    await expect
      .poll(() => html.evaluate((el) => el.classList.contains('dark')))
      .toBe(theme === 'dark');
    const row = button(page, '合成异动员');
    await expect(row).toBeInViewport({ ratio: 1 });
    await expect(button(page, '导出')).toBeInViewport({ ratio: 1 });
    expect(await html.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
      true,
    );
    await shot(page, `roster-${theme}${width}`);
  }

  // 两档视口各核对浅、深主题的名册及抽屉。
  test('浅深外观和两种桌面宽度下原页原行', async ({ page }) => {
    await roster(page);
    for (const width of [1440, 1280]) {
      for (const theme of ['light', 'dark'] as const) {
        await layout(page, width, theme);
        await sameRow(page, theme + width);
      }
    }
  });

  // 关闭详情后当前页、原工号和本行位置不变。
  async function sameRow(page: Page, id: string) {
    const row = button(page, '合成异动员');
    const before = await row.boundingBox();
    await detail(page);
    await expect(button(page, '关闭').last()).toBeInViewport({ ratio: 1 });
    await shot(page, `detail-${id}`);
    await button(page, '关闭').last().click();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect.poll(() => row.boundingBox()).toEqual(before);
    await expect(
      page.locator('tr').filter({ hasText: '合成异动员' }).first(),
    ).toContainText('ST00002');
  }

  // 用真实 Tab 键遍历焦点，不在代码中强制聚焦。
  async function reach(page: Page, target: Locator) {
    await expect(target).toBeVisible();
    for (let index = 0; index < 85; index++) {
      if (await target.evaluate((el) => el === document.activeElement)) return;
      await page.keyboard.press('Tab');
    }
    await expect(target).toBeFocused();
  }

  // 逐一取消所选列，验证焦点仍可继续向下移动。
  async function clearColumns(page: Page) {
    const boxes = page.locator('label input.accent-primary:checked');
    await expect(boxes.first()).toBeVisible();
    const total = await boxes.count();
    for (let index = 0; index < total; index++) {
      await reach(page, boxes.first());
      await page.keyboard.press('Space');
    }
    await expect(boxes).toHaveCount(0);
  }

  // 全程键盘打开导出、取消选列，核对提示并关闭抽屉。
  test('仅键盘操作导出抽屉和未选列弹窗', async ({ page }) => {
    await roster(page);
    await reach(page, button(page, '导出'));
    await page.keyboard.press('Enter');
    await clearColumns(page);
    await reach(page, button(page, '导出').last());
    await page.keyboard.press('Enter');
    await expect(page.getByText('请至少选一列')).toBeVisible();
    await reach(page, button(page, '知道了'));
    await page.keyboard.press('Enter');
    await expect(page.getByText('请至少选一列')).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(page.getByText('选择要导出的列')).toHaveCount(0);
  });

  // 用浏览器的工作表解析器仅返回标题和前导零断言，不记录资料。
  async function workbook(page: Page, path: string) {
    const xml = execFileSync(
      'unzip',
      ['-p', path, 'xl/worksheets/sheet1.xml'],
      { encoding: 'utf8' },
    );
    return page.evaluate((content) => {
      const doc = new DOMParser().parseFromString(content, 'application/xml');
      const rows = [...doc.querySelectorAll('row')];
      const titles = [...(rows.shift()?.querySelectorAll('c') ?? [])].map(
        (c) => c.textContent,
      );
      const index = titles.indexOf('工号');
      const found = rows.some(
        (row) => row.querySelectorAll('c')[index]?.textContent === '0008',
      );
      return { found, rows: rows.length, titles };
    }, xml);
  }

  // 实际发送选列并按页面顺序逐列核对工作表。
  async function verifyExport(page: Page) {
    const titles = await page
      .locator('label:has(input.accent-primary:checked)')
      .allTextContents();
    expect(titles).toHaveLength(10);
    const accepted = page.waitForResponse((r) =>
      r.url().endsWith('/enterprise-personnel-daily/export'),
    );
    await button(page, '导出').last().click();
    const response = await accepted;
    expect(response.ok()).toBe(true);
    const { requestId } = await response.json();
    expect(Boolean(requestId)).toBe(true);
    await downloadSheet(
      page,
      requestId,
      titles.map((t) => t.trim()),
    );
  }

  // 先确认导出回执，再下载本轮生成的文件。
  test('花名册下载保留选列顺序及前导零', async ({ page }) => {
    await roster(page);
    const row = button(page, '合成异动员');
    const before = await row.boundingBox();
    await button(page, '导出').click();
    await expect(page.getByText('选择要导出的列')).toBeVisible();
    await verifyExport(page);
    await button(page, '关闭').last().click();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect.poll(() => row.boundingBox()).toEqual(before);
  });

  // 生成中的记录需要手动核对结果，全程不再次发起导出。
  async function readyExport(page: Page) {
    const row = page
      .getByRole('dialog')
      .locator('tbody tr')
      .filter({ hasText: '花名册' })
      .first();
    const ready = row.getByRole('button', { name: /^下\s*载$/ });
    const check = row.getByRole('button', { name: '核对结果' });
    await expect
      .poll(
        async () => {
          if ((await check.isVisible()) && (await check.isEnabled()))
            await check.click();
          return (await ready.isVisible()) && (await ready.isEnabled());
        },
        { timeout: 12_000 },
      )
      .toBe(true);
    return ready;
  }

  // 下载申请号必须与本次回执一致，不接受历史文件。
  async function downloadSheet(
    page: Page,
    requestId: string,
    titles: string[],
  ) {
    await shot(page, 'export-check');
    const ready = await readyExport(page);
    const file = page.waitForEvent('download');
    const fetch = page.waitForRequest((r) =>
      r.url().endsWith('/enterprise-personnel/exports/download'),
    );
    await ready.click();
    const ticket = await fetch;
    expect(ticket.postDataJSON().requestId === requestId).toBe(true);
    const download = await file;
    expect(download.suggestedFilename()).toBe('花名册.xlsx');
    const path = await download.path();
    expect(await workbook(page, path)).toEqual({
      found: true,
      rows: 5,
      titles,
    });
    await download.delete();
  }
});

// 取消后按原单号核对，不依赖员工是否已经填过姓名。
async function entryCase(page: Page, previous?: string): Promise<string> {
  const loaded = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel/entries/list'),
  );
  await (previous ? page.reload() : openPage(page, 'personnel/entry'));
  const response = await loaded;
  expect(response.status()).toBe(200);
  const { items } = await response.json();
  const matches = items.filter(
    (row: { caseId: string; employeeName?: string }) =>
      previous ? row.caseId === previous : row.employeeName === '合成填报员',
  );
  expect(matches.length).toBe(1);
  const { caseId, progress } = matches[0];
  expect(typeof caseId === 'string' && caseId.length > 0).toBe(true);
  expect(progress).toBe(previous ? '已取消' : '待填写');
  return caseId;
}

// 仅取消待填原单，已取消的历史记录不能再阻挡资料权限保存。
async function cancelPending(page: Page) {
  const original = await entryCase(page);
  const row = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: '合成填报员' });
  await expect(row).toHaveCount(1);
  await row.getByRole('button', { name: '取消办理' }).click();
  await page.locator('textarea:visible').fill('本人已确认不再办理本次入职');
  await button(page, '确定取消合成填报员的入职吗？').click();
  const cancelled = page
    .locator('tr.vxe-body--row')
    .filter({ has: page.getByText('已取消', { exact: true }) });
  await expect(cancelled).toHaveCount(1);
  const current = await entryCase(page, original);
  expect(current === original).toBe(true);
  await expect(cancelled).toHaveCount(1);
  await shot(page, '10-cancelled-access');
}

// 预览和正式保存都要排除已取消单，只取在办及阻挡数量。
async function confirmMatrix(page: Page, action: 'preview' | 'save') {
  const result = page.waitForResponse((r) =>
    r.url().endsWith(`/enterprise-personnel-fields/${action}`),
  );
  await button(
    page,
    action === 'preview' ? '查看改动并保存' : '确认保存',
  ).click();
  const response = await result;
  expect(response.status()).toBe(200);
  const { blocked, inProgress } = await response.json();
  expect(blocked ?? 0).toBe(0);
  expect(inProgress ?? 0).toBe(0);
}

// 公司负责人经正式预览增减门店工资查看权。
async function changeVisibility(page: Page, enabled: boolean) {
  const field = page
    .locator('tr')
    .filter({ has: page.getByText('工资金额', { exact: true }) });
  const view = field.locator('td').nth(2).getByRole('checkbox').first();
  await expect(view).toBeEnabled();
  await view.setChecked(enabled);
  await confirmMatrix(page, 'preview');
  await page.locator('#field-change-reason').fill('联验门店查看范围变动');
  await shot(page, enabled ? 'grant' : 'revoke');
  await confirmMatrix(page, 'save');
  await expect(page.locator('#field-change-reason')).toHaveCount(0);
}

// 轮询不得重取详情，响应也只能包含版本。只断言字段名，不输出数据。
async function observeVersion(page: Page) {
  const response = await page.waitForResponse(
    (r) =>
      r.url().endsWith('/enterprise-personnel-daily/detail') &&
      r.request().postDataJSON().accessOnly === true,
  );
  expect(Object.keys(response.request().postDataJSON()).sort()).toEqual([
    'accessOnly',
    'key',
    'snapshot',
  ]);
  expect(response.ok()).toBe(true);
  const data = await response.json();
  expect(Object.keys(data)).toEqual(['accessVersion']);
  expect(Boolean(data.accessVersion)).toBe(true);
}

// 两个账号使用独立浏览器上下文，对方不做刷新或切换动作。
test('保存后门店正打开的详情收回工资', async ({ browser, page }) => {
  test.skip(!accessOnly, '需先取消入职的收权专库');
  await login(page);
  await cancelPending(page);
  await openPage(page, 'roles/personnel-fields');
  await changeVisibility(page, true);
  const other = await browser.newPage();
  try {
    await roster(other, 'reviewer_store');
    await expect(detail(other)).resolves.toBe(true);
    const amount = other.getByText('工资金额', { exact: true });
    await expect(amount).toBeVisible();
    await Promise.all([observeVersion(other), changeVisibility(page, false)]);
    await expect(amount).toHaveCount(0, { timeout: 8000 });
  } finally {
    await other.close();
  }
});
