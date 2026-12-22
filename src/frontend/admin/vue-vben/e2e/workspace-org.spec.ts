// 仅使用 0008 独立合成企业，分别执行首日开店、下一日改隶与重新登录后的历史复查。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  capture,
  control,
  evidence,
  isCall,
  paths,
  row,
} from './holo-directory.tools';

const base = 'http://127.0.0.1:5678/#';
const stage = process.env.HOLO_ORG_STEP;
const store = '滨江店';
const brand = '云松品牌';
const target = '云溪品牌';

test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 960, width: 1550 },
});
test.setTimeout(90_000);

// 每次从登录页选企业初始账套，旧缓存不能代替后台回读。
async function login(page: Page) {
  const name = process.env.PLAT_ADMIN;
  const secret = process.env.PLAT_PASSWORD;
  if (!name || !secret) throw new Error('缺少隔离企业账号');
  await page.goto(`${base}/auth/login`);
  await page.locator('input').first().fill(name);
  const pass = page.locator('input[type=password]');
  try {
    await pass.fill(secret);
  } catch {
    throw new Error('登录控件不可用');
  }
  await pass.press('Enter');
  await control(page, 'book-1').click();
  await expect(control(page, 'workbench-book')).toBeVisible();
  await page.goto(base + paths['org-units']);
  await expect(control(page, 'org-day')).toBeVisible();
  await expect(row(page, brand)).toBeVisible();
}

// 同一核准件的两次受理使用本页生成的原请求号。
async function preview(page: Page, move: boolean) {
  await row(page, move ? store : brand)
    .getByTestId('org-review')
    .click();
  await control(page, 'org-approval').click();
  const id = move ? 'qa8-move' : 'qa8-open';
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: id })
    .click();
  const reply = page.waitForResponse((r) =>
    isCall(r, 'POST', 'enterprise-org/preview'),
  );
  await control(page, 'org-preview').click();
  const previewed = await reply;
  expect(previewed.status()).toBe(200);
  await expect(control(page, 'org-impact')).toContainText(
    move ? target : brand,
  );
  await capture(page, move ? '03-move-preview' : '01-open-preview');
}

// 先验证办理回执，再等当日组织锚点可见。
async function applyChange(page: Page, move: boolean) {
  await preview(page, move);
  const reply = page.waitForResponse((r) =>
    isCall(r, 'POST', 'enterprise-org/apply'),
  );
  const read = page.waitForResponse((r) =>
    isCall(r, 'GET', 'enterprise-org/tree'),
  );
  await control(page, 'org-confirm').click();
  const response = await reply;
  expect(response.status()).toBe(200);
  const data = (await response.json()) as { id: number };
  expect(data.id).toBeGreaterThan(0);
  const reread = await read;
  expect(reread.status()).toBe(200);
  await expect(row(page, store)).toContainText(brand);
  await evidence({ org: data.id });
  await capture(page, move ? '04-original' : '02-store');
}

// 切换日期只能查看，不得办理历史审批，回到今天还原原隶属关系。
async function history(page: Page) {
  const input = control(page, 'org-day');
  const today = await input.inputValue();
  const date = new Date(`${today}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + 1);
  await input.fill(date.toISOString().slice(0, 10));
  await expect(row(page, store)).toContainText(target);
  await expect(page.getByTestId('org-review')).toHaveCount(0);
  await capture(page, '05-next-day');
  await control(page, 'org-today').click();
  await expect(row(page, store)).toContainText(brand);
  await expect(input).toHaveValue(today);
}

// 已核统计、职责依据和新旧候选差异均需来自本次查询。
async function summary(page: Page) {
  await control(page, 'org-summary').click();
  await expect(control(page, 'org-counts')).toContainText('1');
  await expect(control(page, 'org-parties')).toContainText('issuer');
  await expect(control(page, 'org-differences')).toContainText('R-001');
  await capture(page, '06-summary');
}

test('原组织树核准办理及预约回读', async ({ page }) => {
  if (!['move', 'open', 'verify'].includes(stage ?? ''))
    throw new Error('需指定已就绪的隔离企业核准阶段');
  await login(page);
  if (stage !== 'verify') await applyChange(page, stage === 'move');
  if (stage !== 'open') {
    await history(page);
    await summary(page);
  }
});
