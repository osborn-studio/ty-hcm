// 仅在本轮本机隔离副本从首页登录，禁止保存含凭据的跟踪。
import type { Page, TestInfo } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { isolate } from './org01-isolation';

// 本机联验关闭跟踪和后台缓存。
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
  viewport: { height: 768, width: 1366 },
});
test.setTimeout(150_000);
const ready = expect.configure({ timeout: 25_000 });

// 保持真实首页与登录，候选变化由隔离场景在真实只读结果上裁剪。
async function openPending(page: Page, origin: string) {
  const password = process.env.UX_SAMPLE_PASSWORD;
  if (!password) throw new Error('缺少本机合成样本');
  await page.goto(origin);
  await page.locator('input').first().fill('demo_admin');
  const field = page.locator('input[type=password]');
  await field.fill(password);
  await field.press('Enter');
  await ready(page.getByTestId('book-pending')).toBeVisible();
}

// 未选阶段只允许用户自己确认，不允许越过选账直接查询业务。
function countRequests(page: Page) {
  const selections: string[] = [];
  const business: string[] = [];
  page.context().on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (path.endsWith('/books/select'))
      selections.push(JSON.stringify(request.postDataJSON()));
    if (/\/admin\/v1\/(?:hcm|enterprise-|workflow)/u.test(path))
      business.push(path);
  });
  return { business, selections };
}

// 页面收到的是合成候选变化，网络中断使用真实浏览器中止。
async function restrictList(page: Page) {
  let stage = 'two';
  await page.context().route('**/admin/v1/books', async (route) => {
    if (stage === 'failed') return route.abort('failed');
    const response = await route.fetch({ maxRedirects: 0 });
    const data = await response.json();
    if (stage === 'live' || data.selectedId) return route.fulfill({ response });
    // 只减少可见候选，不伪造资格或向服务端写授权。
    const ids = projected(stage);
    data.items = data.items.filter((item: { id: string }) =>
      ids.includes(item.id),
    );
    const size = data.items.length;
    console.log(
      '隔离候选投影',
      stage,
      response.status(),
      size,
      !!data.mustReselect,
    );
    return route.fulfill({ json: data, response });
  });
  // 只由当前隔离上下文控制阶段。
  return (next: string) => {
    stage = next;
  };
}

// 只保留样本中已有的对象。
function projected(stage: string) {
  if (stage === 'two') return ['1', '2'];
  return stage === 'empty' ? [] : ['2'];
}

// 成功空集和暂时无法读取均须清空旧候选，两种情况分开提示。
async function interrupt(page: Page, kind: string, info: TestInfo) {
  await page.getByTestId('book-refresh').click();
  const empty = kind === 'empty';
  const warning = page.getByTestId(empty ? 'book-limited' : 'book-error');
  await ready(warning).toContainText(
    empty ? '暂无可用账套' : '暂时无法读取，请重试',
  );
  await expect(
    page.getByTestId(empty ? 'book-error' : 'book-limited'),
  ).toHaveCount(0);
  await expect(page.getByTestId('book-2')).toHaveCount(0);
  await expect(page.getByTestId('book-refresh')).toBeEnabled();
  await expect(page.getByTestId('book-logout')).toBeVisible();
  await page.screenshot({ path: info.outputPath('restricted.png') });
}

// 仅余乙也要等本人确认，重载与同一登录的其他窗口不得代选。
async function waiting(page: Page, origin: string, info: TestInfo) {
  await page.getByTestId('book-refresh').click();
  await ready(page.getByTestId('book-2')).toBeVisible();
  await page.reload();
  await ready(page.getByTestId('book-2')).toBeVisible();
  const peer = await page.context().newPage();
  await peer.goto(origin);
  await ready(peer.getByTestId('book-2')).toBeVisible();
  await page.bringToFront();
  await ready(page.getByTestId('book-2')).toBeVisible();
  await page.screenshot({ path: info.outputPath('manual.png') });
  return peer;
}

// 选账及之后的个人信息和选中值由真实服务核验。
async function confirm(page: Page, peer: Page) {
  const post = page.waitForResponse((r) => r.url().endsWith('/books/select'));
  const loaded = post.then(() => readSelection(page));
  await page.getByTestId('book-2').click();
  const answer = await post;
  expect(answer.status()).toBe(200);
  expect(answer.request().postDataJSON()).toEqual({ bookId: '2' });
  const [me, books] = await loaded;
  expect(me?.status()).toBe(200);
  const list = await books?.json();
  expect(list?.selectedId).toBe('2');
  // 两页最后都回到本人确认的工作台。
  for (const tab of [page, peer])
    await ready(tab.getByTestId('workbench-book')).toContainText(
      '云松品牌账套',
    );
}

// 选账响应后才开始接受新身份与候选回读。
function readSelection(page: Page) {
  return Promise.all(
    ['me', 'books'].map((path) =>
      page.waitForResponse((r) => r.url().endsWith(`/${path}`)),
    ),
  );
}

// 空集和读取中断分开取证。
for (const kind of ['empty', 'failed']) {
  test(`01-02c 待选中断和恢复 ${kind}`, async ({ page }, info) => {
    const origin = await isolate(page.context());
    const stage = await restrictList(page);
    await openPending(page, origin);
    await page.screenshot({ path: info.outputPath('pending.png') });
    const counters = countRequests(page);
    stage(kind);
    await interrupt(page, kind, info);
    stage('one');
    const peer = await waiting(page, origin, info);
    // 未确认前不能有任何选账或乙业务请求。
    expect(counters).toEqual({ business: [], selections: [] });
    stage('live');
    await confirm(page, peer);
    expect(counters.selections).toEqual([JSON.stringify({ bookId: '2' })]);
  });
}

// 同一待选窗口重新聚焦时重查，受限提示不能停留在旧候选上。
test('01-02c 重新聚焦时读取中断，恢复只余乙仍待确认', async ({ page }) => {
  const origin = await isolate(page.context());
  const stage = await restrictList(page);
  await openPending(page, origin);
  await page.waitForLoadState('networkidle');
  const counters = countRequests(page);
  // 脚本派发聚焦，只验证真实浏览器监听器。
  stage('failed');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByTestId('book-error')).toBeVisible();
  stage('one');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByTestId('book-2')).toBeVisible();
  expect(counters).toEqual({ business: [], selections: [] });
});
