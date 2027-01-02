// 新员工用手机从头填到提交，再按退回原因补交。断网、填错、别处改过和登录过期都在途中走一遍。
import type { Browser, Locator, Page } from '@playwright/test';

import { Buffer } from 'node:buffer';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  documentNumber,
  enterProfile,
  input,
  material,
  openForm,
  syntheticImage,
} from './personnel/applicant';
import {
  applicant,
  button,
  desktop,
  login,
  openPage,
  shot,
} from './personnel/browser';

desktop();
// 手机宽度，按触屏操作。
test.use({
  hasTouch: true, // 手指点按
  isMobile: true, // 按手机网页排版
  viewport: { height: 844, width: 390 }, // 常见手机尺寸
});

const bar = 60; // 手机外框固定底栏的高度

// 外框的底栏由另一处加，这里先放一个同样高的占位，检查按钮有没有让开。
async function tabbar(page: Page) {
  await page.evaluate((height) => {
    document.documentElement.style.setProperty('--os-tabbar', `${height}px`);
    if (document.querySelector('#tabbar')) return;
    const block = document.createElement('div');
    block.id = 'tabbar';
    block.style.cssText = `position:fixed;inset:auto 0 0;height:${height}px;z-index:9;background:#ccc`;
    document.body.append(block);
  }, bar);
}

// 按钮在底栏上面，中心点按下去就是它自己。
async function reachable(target: Locator) {
  await expect(target).toBeInViewport({ ratio: 1 });
  const state = await target.evaluate((el) => {
    const box = el.getBoundingClientRect();
    const hit = document.elementFromPoint(
      box.x + box.width / 2,
      box.y + box.height / 2,
    );
    return {
      bottom: window.innerHeight - box.bottom, // 离屏幕底边多远
      covered: !el.contains(hit), // 有没有被别的东西盖住
      height: box.height, // 点击高度
    };
  });
  expect(state.covered).toBe(false);
  expect(state.bottom).toBeGreaterThanOrEqual(bar);
  expect(state.height).toBeGreaterThanOrEqual(44);
}

// 本页没有横向滚动，能点的都够大，输入框不会引起手机放大页面。
async function comfortable(page: Page) {
  const result = await page.locator('main.my-entry').evaluate((main) => {
    const shown = (el: Element) => el.getClientRects().length > 0;
    const height = (el: Element) => el.getBoundingClientRect().height;
    const targets = [...main.querySelectorAll('button,summary,label')];
    const fields = [...main.querySelectorAll('input:not([type=checkbox])')];
    return {
      small: targets
        .filter((el) => shown(el) && !(el as HTMLLabelElement).htmlFor)
        .filter((el) => height(el) < 43.5)
        .map((el) => el.textContent?.trim()), // 点击高度不够的
      tiny: fields
        .filter((el) => shown(el))
        .filter((el) => Number.parseFloat(getComputedStyle(el).fontSize) < 16)
        .map((el) => el.id), // 字号不够的
      wide: main.scrollWidth - main.clientWidth, // 横向多出来的宽度
    };
  });
  expect(result).toEqual({ small: [], tiny: [], wide: 0 });
}

// 只断开指定的一类请求，页面本身不重新加载。
async function offline(page: Page, path: string) {
  await page.route(`**${path}`, (route) => route.abort('failed'));
}

// 从首页选一张照片，直接放进那一项。
async function choosePhoto(page: Page, slot: string) {
  const data = await syntheticImage(page, slot);
  await page.locator(`[data-entry="${slot}"] input[type=file]`).setInputFiles({
    buffer: Buffer.from(data, 'base64'),
    mimeType: 'image/png',
    name: 'test.png',
  });
}

// 第一次打开页面要现编译，先等它好，免得算到用例的等待时间里。
test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  await page.goto(process.env.PER_ORIGIN ?? '', { timeout: 120_000 });
  await page.locator('input').first().waitFor({ timeout: 120_000 });
  await page.close();
});

// 每次都从本人账号重新打开，底栏占位跟着补上。
async function start(page: Page) {
  // 已经在登录页时，同一个地址不会重新打开。
  await page.goto('about:blank');
  await login(page, await applicant());
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/欢迎加入/);
  await tabbar(page);
}

test('手机首页 写清几项并直接传照片，断网只重传那一份', async ({ page }) => {
  await start(page);
  await expect(page.getByText(/一共 4 项，已交 0 项，还差 4 项/)).toBeVisible();
  await expect(button(page, '还差 4 项，交齐后可以提交')).toBeDisabled();
  await reachable(button(page, '还差 4 项，交齐后可以提交'));
  await comfortable(page);
  await shot(page, 'self-01-home');
  const card = page.locator('[data-entry="BANK_CARD"]');
  await offline(page, '/my-entry/photo');
  await choosePhoto(page, 'BANK_CARD');
  await expect(card.getByRole('alert')).toContainText('没有上传成功');
  await expect(card.getByRole('alert')).toContainText('文件还在');
  await shot(page, 'self-02-upload-failed');
  await page.unroute('**/my-entry/photo');
  await card.getByRole('button', { name: '重新上传' }).click();
  await expect(page.getByText('银行卡照片已交，已保存')).toBeVisible();
  await expect(page.getByText(/已交 1 项，还差 3 项/)).toBeVisible();
  const done = page.getByRole('list', { name: '已经交的' });
  await expect(done.getByText('银行卡照片').first()).toBeVisible();
  await shot(page, 'self-03-uploaded');
});

test('手机填资料 填错说清怎么改，断网后再送一次', async ({ page }) => {
  await start(page);
  await openForm(page);
  await enterProfile(page, '合成填报员');
  await input(page, 'phone', '12');
  await input(page, 'identity.number', `${documentNumber('080')}0`);
  await reachable(button(page, '下一步：上传照片和材料'));
  await comfortable(page);
  await button(page, '保存').click();
  const phone = page.locator('[data-entry="phone"]');
  await expect(phone).toContainText('手机号位数不对');
  await expect(page.locator('[id="entry-phone"]')).toBeFocused();
  await reachable(page.locator('[id="entry-phone"]'));
  await expect(page.locator('[data-entry="identity.number"]')).toContainText(
    '现在填了 19 位',
  );
  await shot(page, 'self-04-mistakes');
  // 改对以后断网，内容留在页面上。
  await input(page, 'phone', '13900000079');
  await input(page, 'identity.number', documentNumber('080'));
  await offline(page, '/my-entry/save');
  await button(page, '保存').click();
  await expect(page.getByText(/你填的内容还在这一页/)).toBeInViewport();
  await shot(page, 'self-05-offline');
  await page.unroute('**/my-entry/save');
  await button(page, '查询办理结果').click();
  await expect(page.getByText(/刚才那次没有送到/)).toBeVisible();
  await expect(page.locator('[id="entry-name"]')).toHaveValue('合成填报员');
  await button(page, '再送一次').click();
  await expect(page.getByText('已保存', { exact: true })).toBeVisible();
  await shot(page, 'self-06-saved');
});

// 同一个人在电脑上先改好，手机上的旧内容不能直接盖过去。
async function elsewhere(browser: Browser) {
  const context = await browser.newContext({
    isMobile: false,
    viewport: { height: 1080, width: 1440 },
  });
  const other = await context.newPage();
  await login(other, await applicant());
  await openForm(other);
  await input(other, 'phone', '13900000081');
  await button(other, '保存').click();
  await expect(other.getByText('已保存', { exact: true })).toBeVisible();
  await context.close();
}

test('手机填资料 别处改过时两边都看得到', async ({ browser, page }) => {
  await start(page);
  await openForm(page);
  await elsewhere(browser);
  await input(page, 'phone', '13900000079');
  await button(page, '保存').click();
  const title = page.getByText('没有保存，这张入职单刚在别处改过');
  await expect(title).toBeInViewport();
  await comfortable(page);
  await shot(page, 'self-07-conflict');
  await button(page, '保留填写的内容').click();
  await expect(page.locator('[id="entry-phone"]')).toHaveValue('13900000079');
  await button(page, '保存').click();
  await expect(page.getByText('已保存', { exact: true })).toBeVisible();
});

test('手机填资料 登录过期后说清已存和没存的', async ({ page }) => {
  await start(page);
  await openForm(page);
  await input(page, 'phone', '13900000082');
  // 换取新登录也失败，才算真的过期。
  await page.route(/my-entry\/save|refresh[-_]token/, (route) =>
    route.fulfill({
      body: JSON.stringify({ code: 401, message: '' }),
      contentType: 'application/json',
      status: 401,
    }),
  );
  await button(page, '保存').click();
  await expect(page).toHaveURL(/auth\/login/);
  await expect(page.getByText(/登录过期了，请重新登录/)).toBeVisible();
  await shot(page, 'self-08-expired');
  await page.unroute(/my-entry\/save|refresh[-_]token/);
  await start(page);
  await openForm(page);
  await expect(page.locator('[id="entry-phone"]')).toHaveValue(/13900000079$/);
});

test('手机提交 核对一页再交，交完看到到哪一步', async ({ page }) => {
  await start(page);
  await openForm(page);
  await button(page, '下一步：上传照片和材料').click();
  await page.getByRole('checkbox', { name: /一份文件/ }).check();
  await comfortable(page);
  await material(page, 'ID_BOTH');
  await shot(page, 'self-09-photos');
  await reachable(button(page, '下一步：确认并提交'));
  await button(page, '下一步：确认并提交').click();
  await expect(button(page, '提交给 HR')).toBeDisabled();
  await expect(page.getByText(/先勾选/)).toBeVisible();
  await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  await reachable(button(page, '提交给 HR'));
  await comfortable(page);
  await shot(page, 'self-10-review');
  await button(page, '提交给 HR').click();
  await button(page, '确定提交').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(
    'HR 正在核对你的资料',
  );
  await expect(page.getByText(/现在不用补交/)).toBeVisible();
  await expect(page.getByText('身份证两面').first()).toBeVisible();
  await comfortable(page);
  await shot(page, 'self-11-submitted');
});

// 经办 HR 在电脑上退回一项，写明原因。
async function sendBack(browser: Browser) {
  const context = await browser.newContext({
    isMobile: false,
    viewport: { height: 1080, width: 1440 },
  });
  const hr = await context.newPage();
  await login(hr);
  await openPage(hr, 'personnel/entry');
  const row = hr.locator('tr.vxe-body--row').filter({ hasText: '合成填报员' });
  await row.getByRole('button', { name: /核\s*验/ }).click();
  await hr.getByRole('radio', { exact: true, name: '已过期' }).check();
  const item = hr
    .locator('tr')
    .filter({ has: hr.getByText('手机号', { exact: true }) })
    .filter({ has: hr.locator('input[value=return]') });
  await item.getByRole('radio', { name: '退回' }).check();
  await item.locator('input.ant-input').fill('请再核对手机号');
  await button(hr, '退回本人补交 1 项').click();
  await button(hr, '确定退回').click();
  await expect(row).toContainText('补交');
  await context.close();
}

test('手机补交 只改退回的一项', async ({ browser, page }) => {
  await sendBack(browser);
  await login(page, await applicant());
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(
    '要补交的 1 项',
  );
  await tabbar(page);
  await expect(page.getByText('请再核对手机号').first()).toBeVisible();
  await expect(page.locator('input[type=file]')).toHaveCount(0);
  await comfortable(page);
  await shot(page, 'self-12-returned');
  await input(page, 'phone', '13900000078');
  await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  await reachable(button(page, '提交补交内容'));
  await button(page, '提交补交内容').click();
  await button(page, '确定提交').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(
    'HR 正在核对你的资料',
  );
});
