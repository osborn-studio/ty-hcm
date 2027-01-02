// 01-05 分支管理人仅用于裁剪对照，不能证明普通 HR 已有单店资格。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { headline } from './directory-row.tools';
import { isolate, localChrome, loginGroup } from './org01-isolation';

test.use({
  channel: 'chrome',
  launchOptions: localChrome,
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
  viewport: { height: 768, width: 1366 },
});
test.setTimeout(90_000);
test.use({ actionTimeout: 35_000 });

// 仅在授权范围内检索和清空。
async function searchEmpty(page: Page) {
  await expect(page.getByTestId('limited-admin-help')).toContainText(
    '如需核对岗位、负责人或人员资料，请联系企业管理员，说明门店、用途和所需期限',
  );
  await page.getByTestId('keyword').fill('不存在的隔离组织');
  await page.getByTestId('search').click();
  await expect(page.getByTestId('empty')).toContainText(
    '当前可见范围没有匹配资料',
  );
  await page.getByTestId('clear-filter').click();
  await expect(page.getByTestId('org-browser')).toBeVisible({
    timeout: 30_000,
  });
}

test('01-05a 分支管理人对照 只见受限范围，无匹配可清筛选且不泄露计数', async ({
  page,
}) => {
  const origin = await isolate(page.context());
  const paths: string[] = [];
  page.on('request', (request) => paths.push(new URL(request.url()).pathname));
  await loginGroup(page, origin, 'pine');
  await page.goto(`${origin}/#/app/opm/org_unit`);
  await searchEmpty(page);
  expect(paths.filter((path) => path.endsWith('/enterprise-org/tree'))).toEqual(
    [],
  );
  expect(
    paths.filter((path) => path.endsWith('/enterprise-org/visible-tree'))
      .length,
  ).toBeGreaterThan(0);
});

test('01-05b 负责人隐藏样本不显示字段或旧姓名', async ({ page }) => {
  const origin = await isolate(page.context());
  await loginGroup(page, origin, 'pine');
  await page.goto(`${origin}/#/app/opm/org_unit`);
  await expect(page.getByTestId('org-browser')).toBeVisible({
    timeout: 30_000,
  });
  await expect(page.getByText('负责人', { exact: true })).toHaveCount(0);
  await expect(page.getByTestId('org-browser')).not.toContainText(
    /王欣|张三|负责人/u,
  );
  await expect(page.getByTestId('org-leader')).toHaveCount(0);
});

// 仅转发同源回环请求，使用真实会话检查历史拒绝。
async function restricted(page: Page, account: string) {
  const origin = await isolate(page.context());
  let auth = '';
  page.on('request', (request) => {
    if (
      request.url().startsWith(`${origin}/admin/v1/`) &&
      request.headers().authorization
    )
      auth = request.headers().authorization ?? '';
  });
  await loginGroup(page, origin, account);
  expect(!!auth).toBe(true);
  return (query: string) =>
    page.request.get(`${origin}/admin/v1/enterprise-org/visible-tree${query}`, {
      headers: { Authorization: auth },
      maxRedirects: 0,
    });
}

// 只有组织审计不能授予目录读取。
test('01-05a 纯审计拒绝，历史日不例外', async ({ page }) => {
  const get = await restricted(page, 'audit');
  const today = await get('');
  expect(today.status()).toBe(403);
  const denied = await get('?day=2026-12-19');
  expect(denied.status()).toBe(403);
});

// 超时不保留旧字段，回车重试。
async function retryBranch(page: Page) {
  await page.route(
    '**/admin/v1/enterprise-org/visible-tree*',
    (route) => route.abort('timedout'),
    { times: 1 },
  );
  await page.getByTestId('refresh').click();
  await expect(page.getByTestId('load-error')).toBeVisible();
  // 没读到时标题只写页面名，不带旧数量。
  await expect(headline(page)).not.toHaveText(/\d/u);
  await expect(page.getByTestId('org-detail')).toHaveCount(0);
  await page.getByTestId('retry').press('Enter');
  await expect(page.getByTestId('org-browser')).toContainText('滨江店');
}

// 受限投影不能泄露兄弟门店和旧姓名。
async function readBranch(get: Awaited<ReturnType<typeof restricted>>) {
  const result = await get('');
  expect(result.status()).toBe(200);
  const tree = await result.json();
  expect(tree.limited).toBe(true);
  expect(
    tree.items.map((row: { node: { id: number } }) => row.node.id),
  ).not.toContain(5);
  expect(JSON.stringify(tree.items)).not.toMatch(/西湖店|王欣/u);
  expect(!!tree.historyAllowed).toBe(false);
  expect(!!tree.leadersVisible).toBe(false);
  return tree;
}

// 仅把失败请求注入已获权的读链，恢复后必须重新请求。
test('01-05 分支无历史资格，隐藏兄弟店、负责人和旧计数', async ({ page }) => {
  const get = await restricted(page, 'pine');
  await page.goto(new URL('/#/app/opm/org_unit', page.url()).href);
  const tree = await readBranch(get);
  const denied = await get('?day=2026-12-19');
  expect(denied.status()).toBe(403);
  await expect(headline(page)).toContainText(String(tree.items.length));
  await expect(page.getByTestId('org-day')).toHaveCount(0);
  await expect(page.getByTestId('org-browser')).not.toContainText(
    /王欣|西湖店|负责人/u,
  );
  await retryBranch(page);
});

// 核对管理树的历史日期和版本。
async function observeDay(page: Page) {
  const pending = page.waitForResponse((r) =>
    r.url().includes('/enterprise-org/tree?day=2026-12-19'),
  );
  await page.getByTestId('org-day').fill('2026-12-19');
  await page.getByTestId('org-day').press('Tab');
  const response = await pending;
  expect(response.status()).toBe(200);
  const historical = await response.json();
  expect(historical.day).toBe('2026-12-19');
  expect(historical.guardVersion).toBeTruthy();
}

// 查同名节点并从同一会话来回切日期，确认业务依据来自 ReadTree。
async function dates(page: Page) {
  const path = page.getByTestId('org-path');
  await page.getByTestId('org-node-6').click();
  await expect(path).toContainText('滨江店 / 前厅部');
  await page.getByTestId('org-node-7').click();
  await expect(path).toContainText('西湖店 / 前厅部');
  await observeDay(page);
  await page.getByTestId('org-node-8').click();
  await expect(path).toContainText('研发2部');
  await expect(page.getByTestId('org-detail')).toContainText(
    '2026-11-07 至 2026-12-19',
  );
  await expect(page.getByTestId('org-review')).toHaveCount(0);
}

// 当天日期由后端给出。
async function returnToday(page: Page) {
  const pending = page.waitForResponse((r) =>
    r.url().includes('/enterprise-org/tree'),
  );
  await page.getByTestId('org-today').click();
  const response = await pending;
  expect(response.status()).toBe(200);
  const current = await response.json();
  expect(current.day).toBe(current.today);
  expect(current.guardVersion).toBeTruthy();
  await expect(page.getByTestId('org-detail')).toContainText('研发3部');
  await expect(page.getByTestId('org-detail')).toContainText('2026-12-20');
}

test('A 管理人同名、日期往返、岗位及返回', async ({ page }) => {
  const origin = await isolate(page.context());
  await loginGroup(page, origin);
  await page.goto(`${origin}/#/app/opm/org_unit`);
  await dates(page);
  await returnToday(page);
  await page.getByTestId('keyword').fill('滨江');
  await page.getByTestId('search').click();
  await page.getByTestId('org-node-4').click();
  await expect(page.getByTestId('org-detail')).toContainText('未配置');
  await page.getByTestId('org-positions').click();
  await expect(
    page.getByText('值班经理', { exact: true }).first(),
  ).toBeVisible();
  await page.getByTestId('org-return').click();
  await expect(page.getByTestId('org-path')).toContainText('滨江店');
  await expect(page.getByTestId('keyword')).toHaveValue('滨江');
});
