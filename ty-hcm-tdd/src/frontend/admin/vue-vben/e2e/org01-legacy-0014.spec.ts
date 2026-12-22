// 缺失的 0014 专项补测。旧标签刷新前后分别观察，不能代替撤权重登。
import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { isolate } from './org01-isolation';

// 从同一会话产生第二个标签页，不在浏览器持久化凭据。
async function group(page: Page) {
  const origin = await isolate(page.context());
  const secret = process.env.UX_SAMPLE_PASSWORD;
  if (!secret) throw new Error('缺少本轮合成身份');
  await page.goto(origin, { waitUntil: 'domcontentloaded' });
  await page.locator('input').first().fill('demo_admin');
  const password = page.locator('input[type=password]');
  await password.fill(secret);
  await password.press('Enter');
  await page.getByTestId('book-1').click();
  await expect(page.getByTestId('workbench-book')).toContainText('集团总账套');
  const peer = await page.context().newPage();
  await peer.goto(origin);
  await expect(peer.getByTestId('book-switcher')).toContainText('集团总账套');
  return peer;
}

// 只在新文档记录聚合帧数，不写入成员姓名或任何会话内容。
function observe() {
  const sample = { frames: 0, stale: 0 };
  Object.assign(window, { legacyFrames: sample });
  // 包括第一帧与恢复期间每帧的可见旧菜单和成员列表。
  function frame() {
    sample.frames++;
    const stale = document.querySelectorAll(
      '[data-testid=role-members], [data-testid=members], [data-testid=member-save]',
    );
    if (
      [...stale].some((node) => node.getClientRects().length) ||
      /角色管理|集团总账套/u.test(document.body?.innerText ?? '')
    )
      sample.stale++;
    requestAnimationFrame(frame);
  }
  requestAnimationFrame(frame);
}

// 旧标签实际打开成员后，由另一标签显式确认切账。
async function switchBook(page: Page, peer: Page) {
  await page.getByRole('menuitem', { exact: true, name: '角色管理' }).click();
  await page.getByTestId('members').first().click();
  await expect(page.getByTestId('role-members')).toBeVisible();
  await page.addInitScript(observe);
  await peer.getByTestId('book-switcher').click();
  await peer.getByTestId('switch-to-2').click();
  const response = peer.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().endsWith('/books/select'),
  );
  await peer.getByTestId('switch-confirm').click();
  const result = await response;
  expect(result.status()).toBe(200);
}

// 不依赖重登，立即刷新并核对服务端当前授权。
async function reload(page: Page) {
  const read = page.waitForResponse(
    (r) => r.request().method() === 'GET' && r.url().endsWith('/books'),
  );
  await page.reload({ waitUntil: 'commit' });
  const response = await read;
  expect(response.status()).toBe(200);
  const books = await response.json();
  expect(String(books.selectedId)).toBe('2');
  await expect(page.getByTestId('book-switcher')).toContainText('云松品牌账套');
  await expect(page.getByTestId('role-members')).toHaveCount(0);
  await expect(page.getByTestId('members')).toHaveCount(0);
  await expect(page.getByText('角色管理', { exact: true })).toHaveCount(0);
  return page.evaluate(async () => {
    await new Promise(requestAnimationFrame);
    return (
      window as { legacyFrames?: { frames: number; stale: number } } & Window
    ).legacyFrames;
  });
}

test.use({
  channel: 'chrome',
  launchOptions: {
    args: [
      '--disable-background-networking',
      '--disable-notifications',
      '--disable-sync',
      '--proxy-server=127.0.0.1:1',
      '--proxy-bypass-list=127.0.0.1',
      '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
    ],
  },
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
});
test.setTimeout(180_000);

// 切账后禁止原页触发隐式选择或提交旧成员。
test('补测 0014 旧标签刷新首帧与当前授权', async ({ page }, info) => {
  const peer = await group(page);
  let writes = 0;
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().includes('/admin/v1/'))
      writes++;
  });
  await switchBook(page, peer);
  const frames = await reload(page);
  await info.attach('旧页帧数', {
    body: JSON.stringify({ frames, writes }),
    contentType: 'application/json',
  });
  expect(frames?.frames).toBeGreaterThan(0);
  expect(frames?.stale).toBe(0);
  expect(writes).toBe(0);
});
