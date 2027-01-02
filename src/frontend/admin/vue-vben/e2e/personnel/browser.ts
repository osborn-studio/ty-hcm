// 卡 0018 公共浏览器步骤，仅接受独立验收脚本提供的临时环境。
import type { Locator, Page, Response } from '@playwright/test';

import { readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

// 与线稿相同的 1440 宽桌面，使用本机已有浏览器。
export function desktop() {
  test.use({
    channel: 'chrome', // 使用本机已有安装
    colorScheme: 'light', // 与线稿的浅色模式对照
    locale: 'zh-CN', // 中文业务口径
    timezoneId: 'UTC', // 测试时区
    trace: 'off', // 不采集原件和凭据
    viewport: { height: 1080, width: 1440 }, // 窗口尺寸
  });
}

// 所有请求限于本机专属 Vite 代理。
function environment() {
  const {
    PER_ORIGIN: origin,
    PER_PASSWORD: password,
    PER_RUN: root,
  } = process.env;
  if (
    !origin ||
    !/^http:\/\/127\.0\.0\.1:\d{4,5}$/.test(origin) ||
    !password ||
    !root?.startsWith('/tmp/per0018.')
  ) {
    throw new Error('请先启动独立验收环境');
  }
  return { origin, password, root };
}

// 只用平台登录页，不保留登录态、凭据或接口内容。
export async function login(page: Page, user = 'unified_member') {
  const { origin, password } = environment();
  page.setDefaultTimeout(12_000);
  await page.goto(`${origin}/#/auth/login`);
  await page.locator('input').first().fill(user);
  const field = page.locator('input[type=password]');
  // 避免失败回显临时口令。
  await field.fill(password).catch(() => {
    throw new Error('登录控件不可用');
  });
  const result = page.waitForResponse((r) =>
    r.url().endsWith('/admin/v1/login'),
  );
  await field.press('Enter');
  const response = await result;
  expect(response.status()).toBe(200);
  await page.waitForURL(/\/app\//, { timeout: 30_000 });
}

// 通过本人专号登录，专号由独立夹具发单时随机生成。
export async function applicant() {
  return readFile(join(environment().root, 'applicant'), 'utf8');
}

// 用户管理员在受控进程中发行单次凭据，浏览器脚本不读票号和令牌。
export async function activate() {
  const { root } = environment();
  await writeFile(join(root, 'activate'), '', { flag: 'wx' });
  await expect
    .poll(async () =>
      readFile(join(root, 'active'), 'utf8').catch(() => undefined),
    )
    .toBe('');
}

// 保留菜单权限，按后端下发的页面路径直接进入。
export async function openPage(page: Page, path: string) {
  const url = `${environment().origin}/#/app/${path}`;
  await page.goto(url);
  await expect(page).toHaveURL(url);
}

// 原件、号码及表单值不进入证据。只截图经过人工确认安全的视图。
export async function shot(page: Page, figure: string) {
  const mask = page.locator(
    'img,canvas,iframe,object,embed,input[type=password]',
  );
  // 防止登录通知、加载蒙层挡住列头及可操作区域。
  await page
    .locator(
      '.ant-notification-notice:visible, .ant-spin-spinning:visible, .vxe-loading.is--visible:visible',
    )
    .first()
    .waitFor({ state: 'hidden' });
  await page.screenshot({
    animations: 'disabled', // 截取稳定界面
    mask: [
      mask,
      page.getByText(/\d{6,}/),
      page.locator('input[data-entry], [data-entry] input.ant-input'),
    ], // 隐去原件
    maskColor: '#e3e8ef', // 遮挡色
    path: join(environment().root, 'shots', `${figure}.png`), // 独占临时目录
  });
}

// 两字按钮会插入空格，以屏幕所示中文准确匹配。
export function button(page: Page, name: string) {
  return page.getByRole('button', {
    name: new RegExp(`^${[...name].join(String.raw`\s*`)}$`),
  });
}

// 退回和重新识别用同一个地址，带退回项目的才是退回。
function returned(response: Response) {
  const request = response.request();
  if (!request.url().endsWith('/enterprise-personnel-verify/item/verify'))
    return false;
  const { returns = [] } = request.postDataJSON() as { returns?: unknown[] };
  return returns.length > 0;
}

// 确定退回，等办成了才算完。待核验的行里本来就有「请本人补交」按钮，
// 只等“补交”会马上通过，页面一关请求就断了。
export async function confirmReturn(page: Page, row: Locator) {
  // 页面先等证件照片显示出来再提交，最多等 30 秒。
  const done = page.waitForResponse(returned, { timeout: 45_000 });
  await button(page, '确定退回').click();
  const receipt = await done;
  expect(receipt.status()).toBe(200);
  await expect(row).toContainText('待补交');
}

// 对于输入式下拉，从可见选项中选择，不能直接设组件内部值。
export async function choose(page: Page, field: string, label?: string) {
  // 点整个下拉框。已经选过时，里层的输入框被选中的文字盖着，点不到。
  const input = page.locator(`[id="entry-${field}"]`);
  // 外层框不可选时点了没反应，先等它可选。
  await expect(input).toBeEnabled();
  await page.locator('.ant-select').filter({ has: input }).click();
  const list = page.locator('.ant-select-item-option:visible');
  const option = label ? list.filter({ hasText: label }) : list.first();
  await option.click();
}
