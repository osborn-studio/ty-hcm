// 真实授权仅对随机端口、随机隔离模式的合成企业执行，浏览器凭据不落盘。
import type { Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { enterGroup, loginUX, origin, setupUX } from './organization-ux.tools';

setupUX();

async function setupRole(page: Page) {
  const api = process.env.UX_WRITE_API;
  if (
    !api ||
    !/^http:\/\/127\.0\.0\.1:\d+$/u.test(api) ||
    Number(new URL(api).port) < 10_000
  )
    throw new Error('只允许隔离临时服务');
  let auth = '';
  await page.context().route('**/admin/v1/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const authorization = await request.headerValue('authorization');
    if (authorization) auth = authorization;
    const response = await route.fetch({
      maxRedirects: 0,
      url: api + url.pathname + url.search,
    });
    await route.fulfill({ response });
  });
  await enterGroup(page);
  // 只用管理员当前的真实会话，通过原模板服务预览并核准两个候选。
  async function invoke(
    path: string,
    data?: Record<string, unknown>,
    expected = 200,
  ) {
    const res = await page.request.fetch(`${api}/admin/v1/${path}`, {
      data,
      headers: { Authorization: auth },
      maxRedirects: 0,
      method: data ? 'POST' : 'GET',
    });
    const result = await res.json();
    expect(res.status(), `${path} ${String(result.reason ?? '')}`).toBe(
      expected,
    );
    return result;
  }
  const endpoint = 'enterprise-roles/template';
  const v = await invoke(`${endpoint}?roleId=5`);
  const input = {
    action: 'EDIT',
    expectedVersion: v.role.version,
    reason: '隔离验证业务范围',
    requestKey: randomUUID(),
    revision: v.revision,
    roleId: 5,
    rules: [
      {
        bookId: '1',
        itemId: 'view',
        objectIds: ['river', 'west'],
        sourceVersion: 'ux-store',
        until: new Date(Date.now() + 3_600_000 * 6).toISOString(),
      },
    ],
  };
  const reviewed = await invoke(`${endpoint}/preview`, input);
  await invoke(`${endpoint}/apply`, {
    ...input,
    guardVersion: reviewed.guardVersion,
  });
  return invoke;
}
test('门店店长一次确认、三处回读及成员独立重登', async ({ page }) => {
  const invoke = await setupRole(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('org-node-4').click();
  await page.getByTestId('org-grants').click();
  await page
    .locator('tr')
    .filter({ hasText: '门店店长' })
    .getByTestId('members')
    .first()
    .click();
  await page.getByTestId('member-business-4').click();
  const entry = page.getByTestId('member-editor');
  await expect(entry.getByTestId('user-scope-add')).toHaveCount(0);
  await expect(
    entry.getByText('滨江店', { exact: true }).first(),
  ).toBeVisible();
  const box = (id: string) =>
    entry.locator(`input[data-object="${id}"],[data-object="${id}"] input`);
  await expect(box('river')).toBeChecked();
  await expect(box('west')).not.toBeChecked();
  await entry.getByTestId('use-scope-limit').click();
  await expect(entry.getByTestId('scope-expiry')).toContainText('实际截止时间');
  await entry.getByTestId('user-reason').fill('滨江店排班查看');
  await entry.getByTestId('member-preview').click();
  await expect(entry.getByTestId('user-impact')).toContainText('滨江店');
  let writes = 0;
  page.on('request', (r) => {
    if (r.url().endsWith('enterprise-users/editor/apply')) writes++;
  });
  const result = page.waitForResponse((r) =>
    r.url().endsWith('enterprise-users/editor/apply'),
  );
  await entry.getByTestId('user-confirm').click();
  const response = await result;
  expect(response.status()).toBe(200);
  await expect(page.getByTestId('member-business-4')).toHaveText('调整范围');
  expect(writes).toBe(1);
  await page.getByTestId('member-close').click();
  await page.getByTestId('org-return').click();
  await expect(page.getByTestId('org-path')).toContainText('滨江店');
  // 再从同一组织进入，原有范围按当前权限回填，不能再次当作新增。
  await page.getByTestId('org-grants').click();
  await page
    .locator('tr')
    .filter({ hasText: '门店店长' })
    .getByTestId('members')
    .first()
    .click();
  await page.getByTestId('member-business-4').click();
  await expect(entry).toContainText('分配在有效期内');
  await entry.getByTestId('scope-edit').click();
  await expect(box('river')).toBeChecked();
  await expect(box('west')).not.toBeChecked();
  await page.getByTestId('member-back').click();
  await page.getByTestId('member-close').click();
  const editor = await invoke('enterprise-users/editor?userId=4');
  expect(editor.assignments).toMatchObject([{ roleId: 5 }]);
  await page.goto(`${origin}/app/opm/user/list`);
  await page
    .locator('tr')
    .filter({ hasText: '张三' })
    .getByTestId('edit')
    .first()
    .click();
  await expect(page.getByTestId('user-scopes')).toContainText('门店店长');
  await page.evaluate(() => {
    localStorage.clear();
    sessionStorage.clear();
  });
  await page.context().clearCookies();
  await page.goto('about:blank');
  await loginUX(page, 'zhang');
  await page.reload();
  await page.waitForLoadState('networkidle');
  const mine = await invoke('hcm/my-scopes');
  expect(mine.items).toMatchObject([{ itemId: 'view', objectId: 'river' }]);
  // 品牌管理人具备本店目录的转授来源，仍不能查看集团或无本账归属的账号。
  await page.evaluate(() => {
    localStorage.clear();
    sessionStorage.clear();
  });
  await page.context().clearCookies();
  await page.goto('about:blank');
  await loginUX(page, 'pine');
  await expect(page.getByTestId('org-node-4')).toBeVisible();
  await invoke('hcm/allocations?roleId=5');
  await invoke('hcm/allocations?roleId=5&userId=4', undefined, 404);
  await invoke('hcm/allocations?roleId=5&userId=5', undefined, 404);
  await invoke('enterprise-users/editor?userId=4', undefined, 403);
  expect(writes).toBe(1);
});
