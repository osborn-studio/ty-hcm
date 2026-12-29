// 0009 独立识别库。只比较提示和核验状态，不记录图像或号码。
import type { Page } from '@playwright/test';

import { readFile, rm, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';
import { setTimeout as delay } from 'node:timers/promises';

import { expect, test } from '@playwright/test';

import { input } from './personnel/applicant';
import { button, choose, desktop, login, openPage } from './personnel/browser';
import { sample, syntheticOriginal } from './personnel/ocr';

desktop();
test.skip(process.env.PER_OCR_E2E !== '1', '仅用于独立离线识别环境');

// 本轮只处理经隔离脚本创建的专号。
function root() {
  const dir = process.env.PER_RUN;
  if (!dir || !/^\/tmp\/per0018\.\w+$/.test(dir))
    throw new Error('缺少隔离环境');
  return dir;
}

// 每份原件通过页面真实上传归单。
async function upload(page: Page, index: number, slot: string) {
  const row = page.locator(`tr[data-entry="${slot}"]`);
  const buffer = await syntheticOriginal(page, sample(index), slot);
  await row
    .locator('input[type=file]')
    .setInputFiles({ buffer, mimeType: 'image/png', name: 'sample.png' });
  await expect(row.getByText('重新拍')).toBeVisible();
}

// 本人按合成底稿填写，号码不出现在日志和断言。
async function apply(page: Page, index: number) {
  const s = sample(index);
  await login(
    page,
    await readFile(join(root(), 'tmp', `ocr-user-${index}`), 'utf8'),
  );
  await button(page, '去填写').click();
  await input(page, 'name', s.name);
  await input(page, 'phone', s.phone);
  await choose(page, 'identity.kind', '居民身份证');
  await input(page, 'identity.number', s.id);
  await input(page, 'bank.name', s.bank);
  await input(page, 'bank.number', s.number);
  await button(page, '下一步：上传照片和材料').click();
  for (const slot of ['ID_FRONT', 'ID_BACK', 'BANK_CARD'])
    await upload(page, index, slot);
}

// 调用一轮正式后台识别，页面不传入识别结果。
async function round() {
  const done = join(root(), 'recognized');
  await rm(done, { force: true });
  await writeFile(join(root(), 'recognize'), '');
  await expect
    .poll(() => readFile(done, 'utf8').catch(() => ''), { timeout: 65_000 })
    .toMatch(/^\d+$/);
  return Number(await readFile(done, 'utf8'));
}

// 正式服务按分钟续做未完成项。保留同一版本，不重复上传、不补造读数。
async function recognize() {
  const started = Date.now();
  let count = await round();
  if (count < 7) {
    await delay(Math.max(0, started + 61_000 - Date.now()));
    count += await round();
  }
  expect(count).toBe(7);
}

// 员工能看到当前样本的提示，停机时隐藏比对。
const reminders = [
  '银行卡号 · 一致',
  '银行卡号 · 不一致',
  '银行卡号 · 看不清',
  '证件有效期 · 证件在入职时可能已过期，请核对',
  '',
];

// 不重载页面、不主动取回单据，员工在提交前能看到对应的提示。
async function employee(page: Page, index: number) {
  const hint = reminders[index];
  const tips = page.locator('tr[data-entry] td');
  await recognize();
  if (hint) {
    await expect
      .poll(() => tips.filter({ hasText: hint }).count(), { timeout: 20_000 })
      .toBeGreaterThan(0);
    if (index === 0)
      expect(await tips.filter({ hasText: /不一致|看不清|过期/ }).count()).toBe(
        0,
      );
  } else {
    expect(await tips.filter({ hasText: /一致|看不清|过期/ }).count()).toBe(0);
  }
  await expect(button(page, '下一步：确认并提交')).toBeEnabled();
}

// 提示不拦本人确认。
async function submit(page: Page) {
  await button(page, '下一步：确认并提交').click();
  await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  await button(page, '提交给 HR').click();
  await button(page, '确定提交').click();
  await expect(page.getByText('HR 正在核对你的资料')).toBeVisible();
}

// 核对状态和提示，不使用识别原文。
type ReviewItem = {
  recognitionHint?: string; // 识别结论
  state: string; // 核验状态
};

// HR 独立打开员工刚提交的同一张单。
async function openReview(page: Page, index: number) {
  await login(page);
  await openPage(page, 'personnel/entry');
  const row = page.locator('tr[rowid]').filter({ hasText: sample(index).name });
  const read = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-personnel-verify/read'),
  );
  await row.getByRole('button', { name: /^核\s*验$/ }).click();
  const response = await read;
  const { items } = await response.json();
  return items as ReviewItem[];
}

// 七项识别提示与十项待核状态并存，系统不代替核验人勾选。
async function checkHints(page: Page, index: number) {
  const items = await openReview(page, index);
  expect(items.length).toBe(10);
  expect(items.every((item) => item.state === 'PENDING')).toBe(true);
  const hints = items.flatMap((item) =>
    item.recognitionHint ? [item.recognitionHint] : [],
  );
  expect(hints).toHaveLength(7);
  if (index === 0) expect(hints.every((hint) => hint === 'MATCH')).toBe(true);
  if (index === 4) {
    expect(hints.every((hint) => hint === 'MANUAL')).toBe(true);
    await expect(page.getByText(/自动识别暂不可用/).first()).toBeVisible();
  }
}

// 核对待核单页面没有预选结果，提醒位于对应核验项。
async function review(page: Page, index: number) {
  await checkHints(page, index);
  await expect(
    page.getByRole('radio', { exact: true, name: '通过' }),
  ).toHaveCount(10);
  await expect(page.locator('tr input[type=radio]:checked')).toHaveCount(0);
  const tag = ['一致', '不一致', '看不清', '已过期', '请人工核对'][index];
  const key = index === 3 ? '证件有效期' : '银行卡号';
  const target = page
    .locator('tr')
    .filter({ has: page.getByRole('rowheader', { exact: true, name: key }) });
  await expect
    .poll(() => target.locator('.ant-tag').allTextContents())
    .toContain(tag);
}

// 逐份互不依赖，最后一项仅在本机识别进程已停止时执行。
for (const [index, title] of [
  '一致',
  '卡号不同',
  '反光',
  '过期',
  '停机',
].entries()) {
  test(`原件识别-${title}`, async ({ browser, page }) => {
    await apply(page, index);
    await employee(page, index);
    await submit(page);
    const hr = await browser.newPage();
    try {
      await review(hr, index);
    } finally {
      await hr.close();
    }
  });
}
