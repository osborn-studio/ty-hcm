// 仅在本轮本机隔离副本从首页登录，禁止保存含凭据的跟踪。
import type { APIResponse, Page, TestInfo } from '@playwright/test';

import { createHash } from 'node:crypto';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { rowAction, rowWith } from './directory-row.tools';
import { isolate } from './org01-isolation';
import { writePath } from './read-posts.tools';
import { entry, openEntry } from './shell.tools';

// 只启动无头浏览器，禁用敏感跟踪。
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
  viewport: { height: 768, width: 1366 },
});
test.setTimeout(150_000);
const ready = expect.configure({ timeout: 25_000 });

// 每次必须由首页进入，不预置登录状态。
async function login(page: Page) {
  const origin = await isolate(page.context());
  const secret = process.env.UX_SAMPLE_PASSWORD;
  if (!secret) throw new Error('缺少隔离样本');
  page.setDefaultTimeout(20_000);
  await page.goto(origin);
  await page.locator('input').first().fill('demo_admin');
  // 密码由本次独立样本提供。
  const field = page.locator('input[type=password]');
  await field.fill(secret);
  await field.press('Enter');
  await page.getByTestId('book-1').click();
  await ready(page.getByTestId('workbench-book')).toContainText('集团总账套');
  return origin;
}

// 两页必须使用同一个浏览器会话。
async function sibling(page: Page, origin: string) {
  const other = await page.context().newPage();
  await other.goto(origin);
  await ready(other.getByTestId('book-switcher')).toBeVisible();
  await openEntry(other, 'today');
  await ready(other.getByTestId('workbench-book')).toContainText('集团总账套');
  return other;
}

// 只经原顶部入口提交选择。
async function choose(page: Page, id: string) {
  await page.getByTestId('book-switcher').click();
  await page.getByTestId(`switch-to-${id}`).click();
}

test('01-01b 切账后原页不依赖手工刷新', async ({ page }, info) => {
  const other = await sibling(page, await login(page));
  await draft(page, '待清理的切换草稿');
  await Promise.all([observeSwitch(page), observeSwitch(other)]);
  await checkPine(page, other, info);
  await checkGroup(page, other, info);
});
// 第一程由另一窗口发起，验证原页草稿状态清空。
async function checkPine(page: Page, other: Page, info: TestInfo) {
  await choose(other, '2');
  await transition(other, page, info, 'pine');
  await ready(other.getByTestId('workbench-book')).toContainText(
    '云松品牌账套',
  );
  await ready(page.getByTestId('workbench-book')).toContainText('云松品牌账套');
  await expect(page.getByTestId('org-intent')).toHaveCount(0);
  await expect(page.getByTestId('org-browser')).toHaveCount(0);
  // 分页截取两侧的新账工作台。
  await page.bringToFront();
  await page.screenshot({ path: info.outputPath('peer-pine.png') });
  await other.bringToFront();
  await other.screenshot({ path: info.outputPath('owner-pine.png') });
  await Promise.all([auditCounts(page), auditCounts(other)]);
}
// 反向由原窗口确认，并逐页检查。
async function checkGroup(page: Page, other: Page, info: TestInfo) {
  await choose(page, '1');
  await transition(page, other, info, 'group');
  await ready(other.getByTestId('workbench-book')).toContainText('集团总账套');
  await ready(page.getByTestId('workbench-book')).toContainText('集团总账套');
  await other.bringToFront();
  await other.screenshot({ path: info.outputPath('peer-group.png') });
  await page.bringToFront();
  await page.screenshot({ path: info.outputPath('owner-group.png') });
  await Promise.all([auditCounts(page), auditCounts(other)]);
}

// 从获权菜单筛选定位，保留名称和原因两项草稿。
async function draft(page: Page, name: string, node = '6') {
  await openEntry(page, 'org');
  await page.getByTestId('keyword').fill(node === '6' ? '部' : '滨江');
  await page.getByTestId('search').click();
  // 定位原节点并填写两项未提交输入。
  await page.getByTestId(`org-node-${node}`).click({ timeout: 6000 });
  await page.getByTestId('org-rename').click();
  await page.getByTestId('intent-name').fill(name);
  await page.getByTestId('intent-reason').fill('隔离样本核对');
}

// 取消和被拒绝都应保留两侧原来的选择。
test('01-01a 取消零写，拒绝并复核原权后保稿', async ({ page }, info) => {
  const other = await sibling(page, await login(page));
  await draft(page, '隔离草稿');
  let count = 0; // 取消时应为零
  other.on('request', (r) => {
    if (r.url().endsWith('/books/select')) count++;
  });
  await choose(other, '2');
  await expect(other.getByText(/其他窗口尚未保存/u)).toBeVisible();
  await other.screenshot({ path: info.outputPath('warning.png') });
  await other.getByTestId('switch-cancel').click();
  await ready(other.getByTestId('workbench-book')).toContainText('集团总账套');
  await expect(page.getByTestId('intent-name')).toHaveValue('隔离草稿');
  expect(count).toBe(0); // 服务拒绝另行验证
  await rejectSelection(other);
  await expect(page.getByTestId('intent-name')).toBeVisible();
  await expect(page.getByTestId('intent-name')).toHaveValue('隔离草稿');
  await expect(page.getByTestId('keyword')).toHaveValue('部');
  await page.screenshot({ path: info.outputPath('draft.png') });
});

// 真实服务拒绝不存在的候选，随后必须发起获权重查。
async function rejectSelection(page: Page) {
  await choose(page, '2');
  await page.route('**/admin/v1/books/select', (r) =>
    r.continue({ postData: JSON.stringify({ bookId: '99999' }) }),
  );
  // 分别等待拒绝与随后的服务复核。
  const failed = page.waitForResponse((r) => r.url().endsWith('/books/select'));
  const checked = page.waitForResponse((r) => r.url().endsWith('/books'));
  await page.getByTestId('switch-confirm').click();
  const denied = await failed;
  const verified = await checked;
  expect([403, 404, 409]).toContain(denied.status());
  expect(verified.status()).toBe(200);
  await ready(page.getByTestId('workbench-book')).toBeVisible();
}

// 仅记录原请求号摘要，不导出表单、令牌或请求头。
async function prepareRename(page: Page, name: string) {
  await draft(page, name);
  await page.getByTestId('intent-preview').click();
  await expect(page.getByTestId('org-intent')).toContainText('当日直接保存');
  await expect(page.getByTestId('intent-confirm')).toBeVisible();
}

// 截住真实用户发起的原请求，浏览器销毁后由同一隔离上下文保证送达一次。
async function hold(page: Page, action: string) {
  const path = `/admin/v1/enterprise-org/intent/${action}`;
  const ready = page.waitForRequest((r) => r.url().endsWith(path));
  const release = await deferResponse(page, path);

  await page
    .getByTestId(action === 'apply' ? 'intent-confirm' : 'intent-preview')
    .click();
  // 摘要只覆盖原请求号，缺号时不能用于取证。
  const request = await ready;
  expect(new URL(request.url()).origin).toBe(process.env.HR01_ORIGIN);
  const key = request.postDataJSON().requestKey;
  if (typeof key !== 'string' || !key) throw new Error('缺少原请求号');
  const digest = createHash('sha256').update(key).digest('hex');
  console.log('提交', Date.now(), digest);
  return {
    release,
    send: () => page.context().request.fetch(request, { maxRedirects: 0 }),
  };
}

// 只在当前账从页面发起一次选择，以真实回执确定时序。
async function selectPine(other: Page) {
  await choose(other, '2');
  const done = other.waitForResponse((r) => r.url().endsWith('/books/select'));
  await other.getByTestId('switch-confirm').click();
  const selected = await done;
  expect(selected.status()).toBe(200);
  console.log('切账生效', Date.now());
  await ready(other.getByTestId('workbench-book')).toContainText(
    '云松品牌账套',
  );
}

// 送达成功与被授权拒绝分开核对，不把浏览器中止计为拒绝。
async function deliver(held: Awaited<ReturnType<typeof hold>>, early: boolean) {
  console.log('开始送达', Date.now());
  const ack = await held.send();
  console.log('服务响应', Date.now(), ack.status());
  if (early) expect(ack.status()).toBe(200);
  else expect([401, 403, 409]).toContain(ack.status());
  return ack;
}

// 两个时序分开通过真实更名验证。
for (const early of [false, true]) {
  test(`01-01d 实际更名${early ? '先提交后回执' : '切后才送达'}`, async ({
    page,
  }, info) => {
    const other = await sibling(page, await login(page));
    await prepareRename(page, `隔离接待部${Date.now().toString().slice(-6)}`);
    let sent = 0;
    page.context().on('request', (r) => {
      if (r.url().endsWith('/intent/apply')) sent++;
    });
    await page.screenshot({ path: info.outputPath('direct.png') });
    // 比较原请求抵达服务与切账生效的先后。
    const held = await hold(page, 'apply');
    const first = early ? await deliver(held, true) : undefined;
    await selectPine(other);
    held.release(first ?? (await deliver(held, false)));
    console.log('放行回执', Date.now());
    await verifyRename(page, other, info, () => sent);
  });
}
// 核实原页没有重发，保存新账的工作台。
async function verifyRename(
  page: Page,
  other: Page,
  info: TestInfo,
  sent: () => number,
) {
  await ready(page.getByTestId('workbench-book')).toContainText('云松品牌账套');
  await expect(page.getByTestId('org-intent')).toHaveCount(0);
  // 按两页共享的计数检查重发。
  expect(sent()).toBe(1);
  await other.screenshot({
    path: info.outputPath('current.png'),
    timeout: 45_000,
  });
}

// 把选账成功返回的同一对原凭据仅留在测试内存，旧端只尝试一次。
async function raceInput(page: Page) {
  let data!: { access_token: string; refresh_token: string };
  let base = '';
  await page.route(
    '**/admin/v1/books/select',
    async (route) => {
      // 凭据只在当前测试中使用。
      const response = await route.fetch({ maxRedirects: 0 });
      data = await response.json();
      base = response.url().replace(/books\/select$/u, '');
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  await login(page);
  return previousClient(page, base, data);
}
// 登录结束后才读取旧会话，不能通过版本注入绕过客户端。
function previousClient(
  page: Page,
  base: string,
  data: { access_token: string; refresh_token: string },
) {
  expect(new URL(base).origin).toBe(process.env.HR01_ORIGIN);
  if (!data.access_token || !data.refresh_token)
    throw new Error('未取得原会话');
  return async (switched: boolean) => {
    const request = switched // 仅使用原会话
      ? { grant_type: 'refresh_token', refresh_token: data.refresh_token }
      : { bookId: '2' };
    const path = switched ? 'refresh-token' : 'books/select';
    return sendOld(page, base + path, path, {
      data: request,
      headers: { Authorization: `Bearer ${data.access_token}` },
      maxRedirects: 0,
    });
  };
}
// 单次送达并记录旧端拒绝，不能把连接失败计作拒绝。
async function sendOld(
  page: Page,
  url: string,
  path: string,
  options: Parameters<Page['request']['post']>[1],
) {
  const result = await page.request.post(url, options).catch(() => {
    throw new Error('旧端未送达');
  });
  console.log('旧端', path, result.status(), Date.now());
  expect([401, 403, 409]).toContain(result.status());
}

// 仅第一次候选查询注入当前 401，统一拦截器随后以真实凭据续期。
async function renew(page: Page) {
  await page.route(
    '**/admin/v1/books',
    (r) => r.fulfill({ json: { code: 401 }, status: 401 }),
    { times: 1 },
  );
  const renewed = page.waitForResponse(
    (r) => r.url().endsWith('/refresh-token'),
    { timeout: 15_000 },
  );
  await page.getByTestId('book-switcher').click();
  const response = await renewed;
  // 续期后同一登录仍然可以读取候选。
  expect(response.status()).toBe(200);
  console.log('真实续期生效', Date.now());
  await expect(page.getByTestId('switch-to-2')).toBeVisible();
  await page.getByTestId('switch-cancel').click();
}

// 比较同一对原凭据下两种执行顺序。
for (const switched of [true, false]) {
  test(`01-01d 同一对原凭据${switched ? '切账先成' : '续期先成'}`, async ({
    page,
  }, info) => {
    const old = await raceInput(page);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (/\/(?:books\/select|refresh-token)$/u.test(r.url()))
        writes.push(new URL(r.url()).pathname);
    });
    await (switched ? selectPine(page) : renew(page));
    await old(switched);
    // 刷新后仍属于先成功的选择。
    await page.reload();
    await ready(page.getByTestId('workbench-book')).toContainText(
      switched ? '云松品牌账套' : '集团总账套',
    );
    expect(writes).toHaveLength(1);
    await page.screenshot({ path: info.outputPath('race.png') });
  });
}

// 历史和旧链接都按现有权限重建，不能重新出现旧成员或按钮。
async function noMembers(page: Page) {
  await ready(page.getByTestId('book-switcher')).toContainText('云松品牌账套');
  await expect(page.getByTestId('role-members')).toHaveCount(0);
  await expect(page.getByText('角色管理', { exact: true })).toHaveCount(0);
  await expect(entry(page, 'role')).toHaveCount(0);
  await expect(page.getByTestId('members')).toHaveCount(0);
  await expect(page.getByTestId('intent-confirm')).toHaveCount(0);
}
// 禁用通知后仍要核对历史恢复。

test('01-01c 漏通知、旧成员页及历史恢复不能带回名单', async ({
  page,
}, info) => {
  const origin = await login(page);
  const other = await sibling(page, origin);
  const old = await openMembers(page, info);
  const writes = await missStorage(page);
  await selectPine(other);
  await checkHistory(page, old);
  // 回到工作台后检查旧页没有提交。
  await auditCounts(page);
  expect(writes()).toEqual([]);
  expect(
    await page.evaluate(() => Number(sessionStorage.getItem('org01-flash'))),
  ).toBe(0);
  await page.screenshot({ path: info.outputPath('restricted.png') });
});

// 独立上下文不应跟随原会话切换。
test('01-01d 迟到预览不回填，切回原账不能提交，独立登录不变', async ({
  browser,
  page,
}) => {
  const other = await sibling(page, await login(page));
  const independent = await browser.newPage({
    locale: 'zh-CN',
    serviceWorkers: 'block',
  });
  // 确保独立窗口始终关闭。
  try {
    await checkPreview(page, other, independent);
  } finally {
    await independent.close();
  }
});

// 首次重查也断网，原操作持续受限。刷新后确认服务仍保留原选择才能恢复。
test('01-01a 未知结果与中断复核不会自动再次切账', async ({ page }) => {
  await login(page);
  await choose(page, '2');
  let writes = 0;
  await page.route('**/admin/v1/books/select', (r) => {
    writes++;
    return r.abort('failed');
  });
  await page.route('**/admin/v1/books', (r) => r.abort('failed'), { times: 1 });
  await page.getByTestId('switch-confirm').click();
  const retry = page.getByRole('button', { name: /核实账套/u });
  // 只有手工刷新才可以重新核实。
  await expect(retry).toBeVisible();
  await expect(page.getByTestId('workbench-book')).toBeHidden();
  await retry.click();
  await ready(page.getByTestId('workbench-book')).toContainText('集团总账套');
  expect(writes).toBe(1);
});

// 两人同时点选，后到达的原页不得用新会话再次提交。
test('01-01c 并发选择仅一次，隐藏页面恢复前不可操作', async ({ page }) => {
  const peer = await sibling(page, await login(page));
  const idle = await sibling(page, new URL(page.url()).origin);
  await suspendPeer(idle);
  await Promise.all([choose(page, '2'), choose(peer, '2')]);
  let writes = 0;
  page.context().on('request', (r) => {
    if (r.url().endsWith('/books/select')) writes++;
  });
  // 在同一轮事件中派发两次确认。
  await Promise.all(
    [page, peer].map((p) =>
      p.getByTestId('switch-confirm').dispatchEvent('click'),
    ),
  );
  await checkConcurrent([page, peer, idle]);
  expect(writes).toBe(1);
});

// 记录每个新文档的可见帧，仅留下异常帧数，绝不留存旧名单。
function observeFrames() {
  const inspect = () => {
    const visible = document.querySelector(
      '[data-testid="role-members"],[data-testid="members"]',
    );
    if (
      visible &&
      getComputedStyle(visible).visibility === 'visible' &&
      visible.getClientRects().length > 0
    ) {
      // 只记录可见次数，不保留名单。
      sessionStorage.setItem(
        'org01-flash',
        String(Number(sessionStorage.getItem('org01-flash')) + 1),
      );
    }
    requestAnimationFrame(inspect);
  };
  requestAnimationFrame(inspect);
}

// 严格使用本机开发副本正在运行的统一请求通道，不自行构造请求版本。
async function pendingReads(page: Page) {
  let release!: () => void;
  const gate = new Promise<void>((done) => {
    release = done;
  });
  const statuses = [200, 401, 403];
  let count = 0;
  // 等三个真实请求都到达服务后再轮换。
  await delayResponses(page, gate, () => {
    count++;
  });
  const result = readThroughClient(page, statuses);
  await expect.poll(() => count).toBe(3);
  return { release, result, total: () => count };
}

// 同一账套变更凭据，原回包同样过期。
test('01-01d 同账套真实轮换，旧成功和失败都失效', async ({ page }) => {
  await login(page);
  let renewals = 0;
  page.on('request', (r) => {
    if (r.url().endsWith('/refresh-token')) renewals++;
  });
  const held = await pendingReads(page);
  await renew(page);
  held.release();
  expect(await held.result).toEqual([
    'ERR_CANCELED',
    'ERR_CANCELED',
    'ERR_CANCELED',
  ]);
  // 续期只能发生一次。
  expect(held.total()).toBe(3);
  expect(renewals).toBe(1);
  await page.reload();
  await ready(page.getByTestId('workbench-book')).toContainText('集团总账套');
});

// 验证缺失版本在自动重载后仍受限。
test('01-01b 有令牌但版本丢失，运行中和重启都必须受限', async ({
  page,
}, info) => {
  await login(page);
  await page.waitForLoadState('networkidle');
  const key = await page.evaluate(() =>
    Object.keys(localStorage).find((k) => k.endsWith('-book-generation')),
  );
  if (!key) throw new Error('缺少当前版本');
  // 删除共享标记后限制恢复入口。
  const queries = countQueries(page);
  await checkMissing(page, key);
  expect(queries()).toBe(0);
  await page.screenshot({ path: info.outputPath('missing.png') });
  await page.getByRole('button', { name: /退出/u }).click();
  await ready(page.locator('input[type=password]')).toBeVisible();
});

// 同一标签跨重载保留脱敏帧统计，只记录数量，不写业务响应或身份。
function frameAudit() {
  const keys = Object.keys(localStorage);
  const key = keys.find((k) => k.endsWith('-book-generation'));
  const read = () => key && JSON.parse(localStorage.getItem(key) || 'null');
  const start = read()?.choice;
  const count = (k: string) =>
    sessionStorage.setItem(k, String(Number(sessionStorage.getItem(k)) + 1));
  // 每个原文档逐帧核验冻结状态与布局。
  function inspect() {
    const next = read();
    const body = document.body;
    if (start && next && body && (next.pending || next.choice !== start)) {
      const css = getComputedStyle(body);
      const hidden = css.visibility === 'hidden' && css.display === 'none';
      count(body.inert && hidden ? 'masked' : 'exposed');
    }
    requestAnimationFrame(inspect);
  }
  requestAnimationFrame(inspect);
}

// 观察全部未重载旧帧，和新文档首次出现的旧业务元素。
async function observeSwitch(page: Page) {
  await page.evaluate(frameAudit);
  await page.addInitScript(frameAudit);
  await page.addInitScript(observeFrames);
}

// 已发出确认并遮蔽，但服务尚未返回时，两页必须都不可操作。
async function transition(from: Page, to: Page, info: TestInfo, step: string) {
  const resume = await pauseSelection(from);
  await from.getByTestId('switch-confirm').click();
  try {
    for (const [i, tab] of [from, to].entries()) {
      await checkShield(tab, info, step, i);
    }
  } finally {
    resume();
  }
}
// 暂停唯一一次选账请求，直到两页均取证。
async function pauseSelection(from: Page) {
  let resume!: () => void;
  const gate = new Promise<void>((done) => {
    resume = done;
  });
  // 只拦截本次选账，后续操作正常发出。
  await from.route(
    '**/admin/v1/books/select',
    async (route) => {
      await gate;
      await route.continue();
    },
    { times: 1 },
  );
  return resume;
}
// 单页必须隐藏所有业务子元素，刷新按钮仍在视口。
async function checkShield(tab: Page, info: TestInfo, step: string, i: number) {
  await expect(tab.locator('body')).toHaveAttribute('inert', '');
  await expect(tab.getByTestId('book-switcher')).toBeHidden();
  await expect(tab.locator('body')).toHaveCSS('display', 'none');
  await expect(tab.locator('body *:visible')).toHaveCount(0);
  await expect(tab.getByRole('button', { name: /核实账套/u })).toBeInViewport();
  // 逐页激活后保留画面。
  await tab.bringToFront();
  await tab.screenshot({
    path: info.outputPath(`${step}-shield-${i}.png`),
  });
}

// 以实际渲染的遮蔽帧及无越权帧作为恢复判定。
async function auditCounts(page: Page) {
  const counts = await page.evaluate(() => ({
    exposed: Number(sessionStorage.getItem('exposed')),
    flash: Number(sessionStorage.getItem('org01-flash')),
    masked: Number(sessionStorage.getItem('masked')),
  }));
  console.log('帧统计', counts);
  expect(counts.masked).toBeGreaterThan(0);
  expect(counts.exposed).toBe(0);
  expect(counts.flash).toBe(0);
}

// 真实浏览器验证显式 visible 的页签无法穿透父级遮蔽，无需登录或业务接口。
test('01-01b 子元素不能重新显示受限页面，刷新入口可操作', async ({
  page,
}, info) => {
  const origin = await isolate(page.context());
  await page.route('**/admin/v1/**', (r) => r.abort());
  await page.goto(origin);
  // 登录页无需发出业务请求。
  await ready(page.locator('input[type=password]')).toBeVisible();
  await simulateInactive(page);
  await page.screenshot({ path: info.outputPath('shield-check.png') });
  await expect(page.getByText('模拟旧页签')).toBeHidden();
  await expect(
    page.getByRole('button', { name: /核实账套/u }),
  ).toBeInViewport();
  await simulateReturn(page);
});
// 插入显式可见的模拟旧页签，派发失活事件。
async function simulateInactive(page: Page) {
  await page.evaluate(() => {
    const tab = document.createElement('button');
    tab.style.cssText =
      'position:fixed;top:10px;left:10px;visibility:visible;z-index:4000';
    tab.textContent = '模拟旧页签';
    document.body.append(tab);
    window.dispatchEvent(
      new PageTransitionEvent('pagehide', { persisted: true }),
    );
    // 只记录等待时长，不假设定时器调度次数。
    return new Promise<void>((resolve) => window.setTimeout(resolve, 350));
  });
}
// 模拟恢复后允许正常操作，避免永久遮挡造成假通过。
async function simulateReturn(page: Page) {
  await page.evaluate(() =>
    window.dispatchEvent(
      new PageTransitionEvent('pageshow', { persisted: true }),
    ),
  );
  await expect(page.getByText('模拟旧页签')).toBeVisible();
}

// 丢失共享版本后不应查询业务。
function countQueries(page: Page) {
  let queries = 0;
  page.on('request', (r) => {
    if (r.url().includes('/admin/v1/')) queries++;
  });
  return () => queries;
}
// 比较运行中与重启后的受限入口。
async function checkMissing(page: Page, key: string) {
  await page.evaluate((k) => localStorage.removeItem(k), key);
  const retry = page.getByRole('button', { name: /核实账套/u });
  await expect(retry).toBeVisible();
  await page.reload();
  await expect(retry).toBeVisible();
  await expect(page.getByTestId('workbench-book')).toBeHidden();
  expect(
    await page.evaluate((k) => localStorage.getItem(k) === null, key),
  ).toBe(true);
}

// 模拟缓存前失活并验证操作已冻结。
async function suspendPeer(idle: Page) {
  await idle.evaluate(() =>
    window.dispatchEvent(
      new PageTransitionEvent('pagehide', { persisted: true }),
    ),
  );
  await expect(idle.locator('body')).toHaveAttribute('inert', '');
}
// 三个窗口都应重入目标账。
async function checkConcurrent(tabs: Page[]) {
  for (const tab of tabs) {
    await ready(tab.getByTestId('workbench-book')).toContainText(
      '云松品牌账套',
    );
    await expect(tab.getByTestId('workbench-book')).toBeVisible();
  }
}
// 切回原账也不能复用迟到的预览。
async function checkPreview(page: Page, other: Page, independent: Page) {
  await login(independent);
  await draft(page, '隔离延迟预览', '4');
  const held = await hold(page, 'preview');
  const result = await deliver(held, true);
  await selectPine(other);
  held.release(result);
  await noMembers(page);
  // 独立登录保持原选择。
  await ready(independent.getByTestId('workbench-book')).toContainText(
    '集团总账套',
  );
  await choose(other, '1');
  await other.getByTestId('switch-confirm').click();
  await ready(page.getByTestId('workbench-book')).toContainText('集团总账套');
  await expect(page.getByTestId('intent-confirm')).toHaveCount(0);
}
// 保留旧链接并从实际成员页面记录切换前画面。
async function openMembers(page: Page, info: TestInfo) {
  await openEntry(page, 'role');
  await rowAction(rowWith(page, 'members'), 'members');
  await expect(page.getByTestId('role-members')).toBeVisible();
  await page.screenshot({ path: info.outputPath('members.png') });
  return page.url();
}
// 仅阻止本窗口接收选账通知，不阻止业务请求。记下写入地址，只读查询不算。
async function missStorage(page: Page) {
  const writes: string[] = [];
  page.on('request', (r) => {
    const path = writePath(r);
    if (path?.includes('/admin/v1/')) writes.push(path);
  });
  await observeSwitch(page);
  // 仅屏蔽通知，保留监视器核对。
  await page.evaluate(() =>
    window.addEventListener(
      'storage',
      (e) => e.stopImmediatePropagation(),
      true,
    ),
  );
  return () => writes;
}
// 依次检查旧链接、后退、前进和刷新。
async function checkHistory(page: Page, old: string) {
  await noMembers(page);
  await page.goto(old);
  await noMembers(page);
  await page.goBack();
  await noMembers(page);
  await page.goForward();
  await ready(page).toHaveURL(/#\/app\/workbench$/u);
  await ready(page.getByTestId('workbench-book')).toContainText('云松品牌账套');
  await noMembers(page);
  await page.reload();
  await noMembers(page);
}

// 实际成功后才按用例注入旧响应。
async function delayResponses(
  page: Page,
  gate: Promise<void>,
  onRead: () => void,
) {
  await page.route('**/admin/v1/me?old=*', async (route) => {
    // 确认真实查询成功后再延迟交付。
    const actual = await route.fetch({ maxRedirects: 0 });
    expect(actual.status()).toBe(200);
    onRead();
    const status = Number(
      new URL(route.request().url()).searchParams.get('old'),
    );
    await gate;
    await (status === 200
      ? route.fulfill({ response: actual })
      : route.fulfill({ json: { code: status }, status }));
  });
}
// 通过应用自己的请求客户端触发调用。
function readThroughClient(page: Page, statuses: number[]) {
  return page.evaluate(async (values) => {
    const path = '/src/transport/rest/request-api.ts';
    const { requestApi } = await import(/* @vite-ignore */ path);
    return Promise.all(
      // 只返回过期响应的结果类型。
      values.map((n) =>
        requestApi({
          body: null,
          method: 'GET',
          path: `/admin/v1/me?old=${n}`,
        }).then(
          () => 'accepted',
          (error: { code: string } & Error) => error.code,
        ),
      ),
    );
  }, statuses);
}
// 保留原响应，文档销毁时不再向旧页交付。
async function deferResponse(page: Page, path: string) {
  let release!: (response: APIResponse) => void;
  const held = new Promise<APIResponse>((resolve) => {
    release = resolve;
  });
  await page.route(`**${path}`, async (route) => {
    const response = await held;
    await route.fulfill({ response }).catch(() => {
      /* 原文档可能已被销毁 */
    });
  });
  return release;
}
