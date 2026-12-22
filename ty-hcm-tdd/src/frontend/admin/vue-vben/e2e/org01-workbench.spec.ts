// 01-06a/b 从首页核首屏范围、获权动作和查看收起焦点。
import { Buffer } from 'node:buffer';
import { readFile } from 'node:fs/promises';

import { expect, test } from '@playwright/test';

import { openOrg01 } from './org01-ui.tools';

test.use({
  channel: 'chrome',
  launchOptions: {
    args: [
      '--disable-background-networking',
      '--disable-sync',
      '--disable-notifications',
      '--disable-component-update',
      '--disable-default-apps',
      '--disable-extensions',
      '--no-first-run',
      '--proxy-server=127.0.0.1:1',
      '--proxy-bypass-list=127.0.0.1',
      '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
    ],
  },
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
  viewport: { height: 768, width: 1366 },
});

test('1366 首屏范围优先，查看收起恢复原焦点', async ({ page }) => {
  await openOrg01(page, 'HR01_SCOPED_MEMBER');
  await expect(page.getByTestId('workbench-book')).toBeVisible();
  await expect(page.getByText('我的授权范围', { exact: true })).toBeVisible();
  await expect(page.getByTestId('personal-refresh')).toBeVisible();
  const use = page.getByTestId('use-case').first();
  await expect(use).toBeVisible();
  // 首屏可达以浏览器几何为准。
  for (const element of [
    use,
    page.getByTestId('workbench-book'),
    page.getByTestId('personal-refresh'),
    page.locator('[data-personal=until]').first(),
  ]) {
    await expect(element).toBeInViewport({ ratio: 1 });
  }
  const calls: string[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/enterprise-access/use'))
      calls.push(request.method());
  });
  await use.focus();
  await use.click();
  await expect(page.getByTestId('case-text')).toBeVisible();
  await expect(page.getByTestId('download-case')).toHaveCount(0);
  await page.getByTestId('case-close').click();
  await expect(page.getByTestId('case-text')).toHaveCount(0);
  expect(
    await use.evaluate((element) => element === document.activeElement),
  ).toBe(true);
  await use.click();
  await expect(page.getByTestId('case-text')).toBeVisible();
  expect(calls).toEqual(['POST', 'POST']);
  const pending = page.getByTestId('workflow-pending');
  await expect(pending).toBeVisible();
  expect(await pending.textContent()).toMatch(/^\d+$/u);
});

// 传输夹具核实浏览器保存，不作为后台授权或撤回证明。
test('01-06b 模拟仅下载与拒绝，实测文件和清场', async ({ page }) => {
  const files: string[] = [];
  const sample = Buffer.from('合成核对单 205963 / 门店 35');
  const entry = { download: true, id: 'sample', title: '合成下载' };
  let uses = 0;
  await page.route('**/admin/v1/enterprise-access/mine', (route) =>
    route.fulfill({ json: { cases: [entry], total: '1' } }),
  );
  await page.route('**/admin/v1/enterprise-access/use', (route) => {
    expect(route.request().postDataJSON()).toEqual({ caseId: entry.id });
    uses += 1;
    if (uses > 1)
      return route.fulfill({
        json: { code: 403, reason: 'FORBIDDEN' },
        status: 403,
      });
    const decision = { allowed: true, auditId: '1', reason: 'ALLOWED' };
    return route.fulfill({
      json: {
        content: sample.toString('base64'),
        decision,
        filename: 'attendance-35.txt',
      },
    });
  });
  await openOrg01(page, 'HR01_SCOPED_MEMBER');
  page.on('download', (file) => files.push(file.suggestedFilename()));
  const download = page.getByTestId('download-case');
  const event = page.waitForEvent('download');
  await download.click();
  const file = await event;
  const path = await file.path();
  expect(await readFile(path)).toEqual(sample);
  await expect(page.getByTestId('case-text')).toHaveCount(0);
  await expect(page.getByTestId('use-case')).toHaveCount(0);
  // 清掉标题和入口，后续矛盾列表不能重新放出原按钮。
  const denied = page.waitForResponse(
    (r) => r.url().endsWith('/enterprise-access/use') && r.status() === 403,
  );
  await download.click();
  await denied;
  await expect(page.getByTestId('workbench-notice')).toContainText(
    '事项或权限已变化，请刷新',
  );
  await expect(page.getByTestId('workflow-pending')).toBeVisible();
  await expect(download).toHaveCount(0);
  await expect(page.getByText(entry.title)).toHaveCount(0);
  expect(uses).toBe(2);
  expect(files).toEqual(['attendance-35.txt']);
});

// 传输夹具单独核对浏览器筛选、焦点和每次打开。
test('01-06b 模拟流程节点重验和返回', async ({ page }) => {
  const item = {
    actions: ['APPROVE'],
    business: 'CREATE',
    caseId: '7',
    state: 'PENDING',
    title: '合成变更',
  };
  let reads = 0;
  await page.route('**/admin/v1/enterprise-workflow/desk*', (route) =>
    route.fulfill({
      json: { bookId: '1', pending: '1', total: '1', items: [item] },
    }),
  );
  await page.route('**/admin/v1/enterprise-workflow/detail*', (route) => {
    reads += 1;
    const actions = reads === 1 ? ['APPROVE'] : ['RETURN'];
    return route.fulfill({
      json: {
        form: { organization: { name: '合成变更' } },
        item: { ...item, actions },
      },
    });
  });
  await openOrg01(page, 'HR01_SCOPED_MEMBER');
  const tab = page.getByTestId('work-tab-pending');
  await expect(tab).toBeInViewport({ ratio: 1 });
  await tab.click();
  const open = page.getByTestId('work-open-7');
  await open.click();
  await expect(page.getByTestId('work-APPROVE')).toBeVisible();
  await page.getByTestId('work-close').click();
  await expect(open).toBeFocused();
  await expect(tab).toHaveAttribute('aria-pressed', 'true');
  await open.press('Enter');
  await expect(page.getByTestId('work-RETURN')).toBeVisible();
  await expect(page.getByTestId('work-APPROVE')).toHaveCount(0);
  expect(reads).toBe(2);
});
