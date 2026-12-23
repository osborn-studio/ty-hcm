// 验收工具仅接受核验过的临时副本，浏览器只访问前端代理。
import type { BrowserContext, Page } from '@playwright/test';

import { readFileSync } from 'node:fs';
import process from 'node:process';

import { expect } from '@playwright/test';

// 测试浏览器与站点同样限制在回环，不启用后台联网或通知。
export const localChrome = {
  args: [
    '--disable-background-networking',
    '--disable-notifications',
    '--disable-sync',
    '--proxy-server=127.0.0.1:1',
    '--proxy-bypass-list=127.0.0.1',
    '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
  ],
};

// 固定站点和非回环地址在首次导航前拒绝。
function checked(value: string | undefined) {
  if (!value || !/^http:\/\/127\.0\.0\.1:[1-9]\d{4}$/u.test(value))
    throw new Error('须使用本机独立高端口');
  if (new URL(value).origin !== value) throw new Error('隔离地址异常');
  return value;
}

// 核对本次前端和实际接口的双端口与启动记录。
export async function isolate(context: BrowserContext) {
  const web = checked(process.env.HR01_ORIGIN);
  const api = checked(process.env.HR01_API);
  const raw = readFileSync(process.env.HR01_RECORD || '', 'utf8');
  const record = JSON.parse(raw);
  if (web === api || record.web !== web || record.api !== api || !record.run)
    throw new Error('临时环境记录不匹配');
  // 仅允许页面通过同源代理进入本次服务。
  await context.route('**/*', (route) =>
    new URL(route.request().url()).origin === web
      ? route.continue()
      : route.abort('blockedbyclient'),
  );
  return web;
}

// 品牌管理人默认进组织，先核准本店，再核验其工作台账套。
async function branchHome(page: Page, origin: string) {
  await expect(page.getByTestId('org-node-4')).toBeVisible({
    timeout: 30_000,
  });
  await page.goto(`${origin}/#/app/workbench`);
}

// 本轮新规格从真实首页登录，仅使用隔离库已有的合成身份。
export async function loginGroup(
  page: Page,
  origin: string,
  account = 'admin',
) {
  const password = process.env.UX_SAMPLE_PASSWORD;
  if (!password) throw new Error('缺少本机合成样本');
  await page.goto(`${origin}/#/auth/login`);
  await page.locator('input').first().fill(`demo_${account}`);
  const field = page.locator('input[type=password]');
  await field.fill(password);
  await field.press('Enter');
  if (account === 'pine') await branchHome(page, origin);
  if (account === 'admin') await page.getByTestId('book-1').click();
  await expect(page.getByTestId('workbench-book')).toBeVisible({
    timeout: 60_000,
  });
}
