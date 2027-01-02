// 事项 58 只向本进程的测试服务发送离散指令，无公开控制路由。
import type { Page } from '@playwright/test';

import { readFile, rename, rm, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage } from './browser';

// 分支及顺序均由独立启动程序指定，避免普通套件误消费样本。
export function round() {
  desktop();
  test.skip(!process.env.PER_ROUND, '须由独立复测命令选择前置');
  return process.env.PER_ROUND;
}

// 只允许访问 run.sh 创建的独立目录。
export function local(name: string) {
  const root = process.env.PER_RUN;
  if (!root || !/^\/tmp\/per0018\.\w+$/.test(root))
    throw new Error('缺隔离目录');
  return join(root, name);
}

// 先原子发布再等待本次应答，避免读取上次推进的日期。
export async function signal(command: string) {
  await rm(local('round.done'), { force: true });
  await writeFile(local('round.tmp'), command, { flag: 'wx' });
  await rename(local('round.tmp'), local('round.in'));
  const done = () => readFile(local('round.done'), 'utf8').catch(() => '');
  await expect.poll(done, { timeout: 30_000 }).toBe(command);
}

// 按账套的起始日期计算自然日，不使用浏览器时钟。
export async function day(offset = 0) {
  const value = await readFile(local('tmp/base-day'), 'utf8');
  const date = new Date(`${value}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + offset);
  return date.toISOString().slice(0, 10);
}

// 以日期输入框提交，覆盖月末和年末换页。
export async function pick(page: Page, value: string) {
  const modal = page.locator(
    '[role=dialog]:visible .ant-picker-input input:visible',
  );
  const input = (await modal.count())
    ? modal.last()
    : page.locator('.ant-picker-input input:visible').first();
  await input.click();
  await input.fill(value);
  await input.press('Enter');
  await expect(input).toHaveValue(value);
}

// 加载后才断言按钮缺失，避免空表被当作权限通过。
export async function entry(page: Page, name: string, user = 'unified_member') {
  await login(page, user);
  await openPage(page, 'personnel/entry');
  const row = page.locator('tr.vxe-body--row').filter({ hasText: name });
  await expect(row.first()).toBeVisible();
  return row;
}

// 点下后按钮先转圈，名字跟着变，不能拿按钮消失当作已经退回。等服务器办完再离开。
export async function sendBack(page: Page) {
  const changed = page.waitForResponse((r) =>
    r.url().endsWith('/approvals/change'),
  );
  await button(page, '退回给经办人').click();
  const response = await changed;
  expect(response.status()).toBe(200);
  await expect(button(page, '退回给经办人')).toHaveCount(0);
}

// 复用身份切换后的全新页面上下文，不共享任一角色的缓存。
export async function fresh(page: Page, run: (p: Page) => Promise<void>) {
  const browser = page.context().browser();
  if (!browser) throw new Error('缺少浏览器');
  const other = await browser.newPage({
    locale: 'zh-CN',
    timezoneId: 'UTC',
    viewport: { height: 1080, width: 1440 },
  });
  try {
    await run(other);
  } finally {
    await other.close();
  }
}

// 同一人原单与新单共存时，只选可亲验的原单。
export async function inspect(
  page: Page,
  name: string,
  user = 'unified_member',
) {
  const row = await entry(page, name, user);
  await row.getByRole('button', { name: '确认到岗' }).click();
  await expect(page.getByText('实际到岗日期')).toBeVisible();
  await expect(
    page.getByRole('checkbox', { name: /本人、证件/ }),
  ).not.toBeChecked();
}

// 保存本次人工核实，不沿用旧签名。
export async function sign(page: Page) {
  await page
    .locator('[role=dialog]:visible input.ant-input:visible')
    .first()
    .fill('31');
  await page.getByRole('checkbox', { name: /本人、证件/ }).check();
  await expect(button(page, '已到岗')).toBeEnabled();
}
