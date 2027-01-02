// 三类入口均从独立站点登录，预览和真实写入分别记录。
import type { Locator, Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { rowAction } from './directory-row.tools';
import { isolate, localChrome, loginGroup } from './org01-isolation';
import { writePath } from './read-posts.tools';

test.use({
  channel: 'chrome',
  launchOptions: localChrome,
  locale: 'zh-CN',
  serviceWorkers: 'block',
  timezoneId: 'Asia/Shanghai',
  trace: 'off',
  viewport: { height: 768, width: 1366 },
});
test.setTimeout(120_000);
test.use({ actionTimeout: 35_000 });
// 已登录身份只用于同源接口，凭据不得进入报告。
const sessions = new WeakMap<Page, string>();
// 登录后按页面保留同源会话，避免不同身份间串用。
function captureSession(page: Page, origin: string) {
  page.on('request', (request) => {
    const auth = request.headers().authorization;
    if (request.url().startsWith(`${origin}/admin/v1/`) && auth)
      sessions.set(page, auth);
  });
}

test.beforeEach(async ({ page }) => {
  const origin = await isolate(page.context());
  captureSession(page, origin);
  await loginGroup(page, origin);
});

// 既覆盖无尾斜杠的新增，也覆盖带编号的更新和工作流写入。抽屉里的只读查询不算。
function writes(page: Page) {
  const calls: string[] = [];
  page.on('request', (r) => {
    const path = writePath(r);
    if (
      path &&
      /\/(?:positions|enterprise-roles|enterprise-org|enterprise-workflow|enterprise-users)(?:\/|$)/u.test(
        path,
      )
    )
      calls.push(path);
  });
  return calls;
}

// 日期输入框可能聚焦内部子控件，用同一时刻的焦点判断归属。
async function activeStep(root: Locator) {
  // 日期组件的内部子控件未必匹配 :focus，原子读取活动元素及其归属。
  const step = await root.evaluate((el) => {
    const active = document.activeElement;
    return {
      inside: !!active && el.contains(active),
      label:
        active?.closest('[data-testid]')?.getAttribute('data-testid') ||
        active?.tagName ||
        '',
    };
  });
  return step;
}

// 记录每步焦点，原元素再次获得焦点才算绕行完成。
async function cycle(page: Page, root: Locator, reverse = false) {
  const start = await page.locator(':focus').elementHandle();
  if (!start) throw new Error('无首焦点');
  const order: string[] = [];
  for (let n = 0; n < 60; n++) {
    await page.keyboard.press(reverse ? 'Shift+Tab' : 'Tab');
    const step = await activeStep(root);
    order.push(step.label);
    expect(step.inside, order.join(' > ')).toBe(true);
    if (await start.evaluate((el) => el === document.activeElement)) break;
  }
  console.log(reverse ? '反向' : '正向', order);
  expect(order.length).toBeGreaterThan(1);
  expect(await start.evaluate((el) => el === document.activeElement)).toBe(
    true,
  );
}

// 手动确认层默认继续，Esc 后返回原控件。
async function resume(page: Page, trigger: Locator) {
  const panel = page.getByTestId('drawer-discard');
  await expect(panel).toBeVisible();
  await expect(page.getByTestId('drawer-continue')).toBeFocused();
  await cycle(page, panel);
  await cycle(page, panel, true);
  await page.keyboard.press('Escape');
  await expect(panel).toHaveCount(0);
  await expect(trigger).toBeFocused();
}

// 三种关闭均先检查差异，保留草稿后再预览。
async function guards(page: Page, field: Locator, cancel: Locator, x: Locator) {
  await field.focus();
  await page.keyboard.press('Escape');
  await resume(page, field);
  await x.click();
  await resume(page, x);
  await cancel.click();
  await expect(page.getByTestId('drawer-continue')).toBeFocused();
  await page.getByTestId('drawer-continue').click();
  await expect(cancel).toBeFocused();
}

// 捕获当前候选状态，键盘收起后不能误开确认。
async function candidate(page: Page, control: Locator) {
  const input = control.getByRole('combobox');
  await input.focus();
  await page.keyboard.press('ArrowDown');
  await expect(input).toHaveAttribute('aria-expanded', 'true');
  await page.keyboard.press('Shift+Tab');
  await expect(input).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(input).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(input).toHaveAttribute('aria-expanded', 'false');
  await expect(input).toBeFocused();
  await expect(page.getByTestId('drawer-discard')).toHaveCount(0);
}

// 全程通过可交互入口打开。
async function open(page: Page, trigger: Locator) {
  await trigger.focus();
  await page.keyboard.press('Enter');
}

// 放弃后再开，验证实际表单已释放。
async function discard(page: Page, cancel: Locator, trigger: Locator) {
  await cancel.click();
  await page.getByTestId('drawer-discard-confirm').click();
  await expect(trigger).toBeFocused();
  await open(page, trigger);
}

// 键盘展开、Esc 和鼠标重选组织。
async function selectOrganization(page: Page) {
  const org = page.getByTestId('field-orgUnitId');
  await candidate(page, org);
  await org.locator('.ant-select-selector').click();
  await expect(page.locator('.ant-tree-select-dropdown:visible')).toBeVisible();
  await page
    .locator(
      '.ant-tree-select-dropdown:visible .ant-select-tree-node-content-wrapper',
    )
    .first()
    .click();
  await expect(org.locator('.ant-select-selection-item')).toBeVisible();
}

// 仅名称有差异时也必须拦截关闭，不能依赖组织或编码联动。
async function nameOnly(page: Page, name: Locator) {
  await name.fill('仅名称草稿');
  await page.keyboard.press('Escape');
  await resume(page, name);
  await expect(name).toHaveValue('仅名称草稿');
  const cancel = page.getByTestId('cancel');
  await cancel.click();
  await resume(page, cancel);
  await expect(name).toHaveValue('仅名称草稿');
}

// 岗位新增不依赖预填组织。
async function position(page: Page) {
  const name = page.getByTestId('field-name').locator('input');
  await expect(name).toBeFocused();
  const sheet = page.getByRole('dialog').filter({ has: name });
  await cycle(page, sheet);
  await cycle(page, sheet, true);
  await nameOnly(page, name);
  await name.fill('隔离岗位');
  const code = page.getByTestId('field-code').locator('input');
  await code.fill('isolated-position');
  await selectOrganization(page);
  await guards(
    page,
    name,
    page.getByTestId('cancel'),
    sheet.getByRole('button').first(),
  );
  await expect(name).toHaveValue('隔离岗位');
  await expect(code).toHaveValue('isolated-position');
}

test('01-04a/c 岗位候选、双向循环、三种关闭与重开', async ({ page }) => {
  const calls = writes(page);
  await page.goto(new URL('/#/app/opm/position', page.url()).href);
  const trigger = page.getByTestId('create');
  await open(page, trigger);
  await position(page);
  await discard(page, page.getByTestId('cancel'), trigger);
  await expect(page.getByTestId('field-name').locator('input')).toHaveValue('');
  await page.getByTestId('cancel').click();
  await expect(trigger).toBeFocused();
  expect(calls).toEqual([]);
});

// 仅从当前真实可见候选中选取。
async function selectRules(page: Page) {
  const choose = async (id: string, text: string) => {
    await page.getByTestId(id).last().locator('.ant-select-selector').click();
    await page
      .locator('.ant-select-dropdown:visible .ant-select-item-option')
      .filter({ hasText: text })
      .first()
      .click();
  };
  await choose('rule-book', '1');
  await choose('rule-item', '排班查看');
  await choose('rule-objects', '滨江店');
  await page.keyboard.press('Escape');
}

// 从管理功能操作现有角色的模板，多选范围由本次目录给出。
async function configure(page: Page) {
  await page.locator('[data-role-action="TEMPLATE"]:visible').click();
  await page.getByTestId('rule-add').click();
  await selectRules(page);
  const until = new Date(Date.now() + 3_600_000 * 9);
  await page
    .getByTestId('rule-until')
    .last()
    .fill(until.toISOString().slice(0, 16));
  await page.getByTestId('role-reason').fill('隔离模板复核');
  await candidate(page, page.getByTestId('rule-objects').last());
}

// 首尾及候选框分别使用真实控件。
async function antGuards(page: Page, kind: string) {
  const reason = page.getByTestId(`${kind}-reason`);
  const root = page.locator('.ant-drawer-content').filter({ has: reason });
  await reason.focus();
  await cycle(page, root);
  await cycle(page, root, true);
  await guards(
    page,
    reason,
    page.getByTestId(`${kind}-cancel`),
    root.locator('.ant-drawer-close'),
  );
  await expect(reason).not.toHaveValue('');
}

// 通过稳定行编号在固定列找到目标角色。
async function openRole(page: Page) {
  const row = page.locator('tr').filter({ hasText: '门店店长' }).first();
  const id = await row.getAttribute('rowid');
  const trigger = page
    .locator(`tr[rowid="${id}"]`)
    .getByTestId('role-detail')
    .last();
  await open(page, trigger);
  await expect(
    page.getByTestId('role-workspace').locator('summary'),
  ).toBeFocused();
  return trigger;
}

test('01-04b/c 角色模板多选与预览，取消零写', async ({ page }) => {
  const calls = writes(page);
  await page.goto(new URL('/#/app/permission/role', page.url()).href);
  const trigger = await openRole(page);
  await configure(page);
  await antGuards(page, 'role');
  expect(calls).toEqual([]);
  await page.getByTestId('role-preview').click();
  await expect(page.getByTestId('role-impact')).toContainText('隔离模板复核');
  await discard(page, page.getByTestId('role-cancel'), trigger);
  await page.locator('[data-role-action="TEMPLATE"]:visible').click();
  await expect(page.getByTestId('role-reason')).toHaveValue('');
  expect(calls).toEqual(['/admin/v1/enterprise-roles/template/preview']);
});

// 使用合成候选并实际选择。
async function leader(page: Page) {
  const control = page.getByTestId('intent-leader');
  await expect(control.getByRole('combobox')).toBeFocused();
  await control.locator('.ant-select-selector').click();
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '张三' })
    .first()
    .click();
  await page.getByTestId('intent-reason').fill('隔离负责人草稿');
  await candidate(page, control);
  await expect(control).toContainText('张三');
  await antGuards(page, 'intent');
  await expect(page.getByTestId('intent-reason')).toHaveValue('隔离负责人草稿');
}

test('01-04b/c 设置负责人继续后能预览，取消不写', async ({ page }) => {
  const calls = writes(page);
  await page.goto(new URL('/#/app/opm/org_unit', page.url()).href);
  await page.getByTestId('org-node-6').click();
  const trigger = page.getByTestId('org-leader');
  await open(page, trigger);
  await leader(page);
  expect(calls).toEqual([]);
  await page.getByTestId('intent-preview').click();
  await expect(page.getByTestId('intent-confirm')).toBeVisible();
  await discard(page, page.getByTestId('intent-cancel'), trigger);
  await expect(page.getByTestId('intent-reason')).toHaveValue('');
  await expect(page.getByTestId('intent-leader')).not.toContainText('张三');
  expect(calls).toEqual(['/admin/v1/enterprise-org/intent/preview']);
});

// 只经已校验的同源代理回读，禁止重定向及打印响应正文。
async function request(page: Page, path: string, data?: object) {
  const auth = sessions.get(page);
  if (!auth) throw new Error('合成身份尚未登录');
  const response = await page.request.fetch(
    new URL(`/admin/v1/${path}`, page.url()).href,
    {
      data,
      headers: { Authorization: auth },
      maxRedirects: 0,
      method: data ? 'POST' : 'GET',
    },
  );
  expect(response.status()).toBe(200);
  return response.json();
}

// 限定虚构样本的门店与期限。
function grantInput(current: { revision: string; role: { version: string } }) {
  return {
    action: 'EDIT',
    expectedVersion: current.role.version,
    reason: '隔离权限上限',
    requestKey: randomUUID(),
    revision: current.revision,
    roleId: 5,
    rules: [
      {
        bookId: '1',
        itemId: 'view',
        objectIds: ['river', 'west'],
        sourceVersion: 'ux-store',
        until: new Date(Date.now() + 21_600_000).toISOString(),
      },
    ],
  };
}

// 为独立授权单核准范围上限，使用项目合成目录，申请人及样本与既有联验一致。
async function prepareGrant(page: Page) {
  const endpoint = 'enterprise-roles/template';
  const current = await request(page, `${endpoint}?roleId=5`);
  const input = grantInput(current);
  const review = await request(page, `${endpoint}/preview`, input);
  await request(page, `${endpoint}/apply`, {
    ...input,
    guardVersion: review.guardVersion,
  });
}

// 在同源转发之前等待真实双击完成。
async function holdApply(page: Page, path: string) {
  let release!: () => void;
  const gate = new Promise<void>((done) => {
    release = done;
  });
  await page.route(
    `**/${path}`,
    async (route) => {
      await gate;
      await route.fallback();
    },
    { times: 1 },
  );
  return release;
}

// 拦住响应直到完成第二次点击和忙时按键，随后原样转交真实响应。
async function twice(page: Page, button: Locator, path: string) {
  const release = await holdApply(page, path);
  const response = page.waitForResponse((r) => r.url().endsWith(`/${path}`));
  try {
    await button.dblclick();
    await page.keyboard.press('Escape');
    await expect(button).toBeVisible();
    await expect(page.getByTestId('drawer-discard')).toHaveCount(0);
  } finally {
    release();
  }
  const result = await response;
  expect(result.status()).toBe(200);
  return result.json();
}

// 负责人确认前必须出现当日直接保存。
async function previewLeader(page: Page) {
  await page.goto(new URL('/#/app/opm/org_unit', page.url()).href);
  await page.getByTestId('org-node-6').click();
  await page.getByTestId('org-leader').click();
  await page
    .getByTestId('intent-leader')
    .locator('.ant-select-selector')
    .click();
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '张三' })
    .first()
    .click();
  await page.getByTestId('intent-reason').fill('合成负责人独立核对');
  await page.getByTestId('intent-preview').click();
  await expect(page.getByTestId('org-intent')).toContainText('当日直接保存');
}

// 负责人确认与角色分配必须可以独立核对。
async function direct(page: Page) {
  await previewLeader(page);
  const result = await twice(
    page,
    page.getByTestId('intent-confirm'),
    'enterprise-org/intent/apply',
  );
  expect(result.id).toBe(6);
  await expect(page.getByTestId('org-intent')).toHaveCount(0);
  await page.getByTestId('org-node-6').click();
  await expect(page.getByTestId('org-detail')).toContainText('张三');
  const user = await request(page, 'enterprise-users/editor?userId=4');
  expect(user.assignments ?? []).toEqual([]);
}

// 使用门店预填并核对两家店。
async function openMember(page: Page) {
  await page.getByTestId('org-node-4').click();
  await page.getByTestId('org-grants').click();
  await rowAction(
    page.locator('tr').filter({ hasText: '门店店长' }),
    'members',
  );
  await page.getByTestId('member-business-4').click();
  const entry = page.getByTestId('member-editor');
  const box = (id: string) =>
    entry.locator(`input[data-object="${id}"],[data-object="${id}"] input`);
  await expect(box('river')).toBeChecked();
  await expect(box('west')).not.toBeChecked();
  return entry;
}

// 组织预填后只授权目标门店，角色独立办理。
async function member(page: Page) {
  const entry = await openMember(page);
  await entry.getByTestId('use-scope-limit').click();
  await entry.getByTestId('user-reason').fill('滨江店排班查看');
  await entry.getByTestId('member-preview').click();
  await expect(entry.getByTestId('user-impact')).toContainText('滨江店');
  await twice(
    page,
    entry.getByTestId('user-confirm'),
    'enterprise-users/editor/apply',
  );
  await expect(page.getByTestId('member-business-4')).toHaveText('调整范围');
  await page.getByTestId('member-close').click();
  const updated = await request(page, 'enterprise-users/editor?userId=4');
  expect(updated.assignments).toMatchObject([{ roleId: 5 }]);
}

// 新上下文验证本人范围，不能复用经办人的凭据。
async function verifyMember(page: Page) {
  const browser = page.context().browser();
  if (!browser) throw new Error('缺少独立浏览器');
  const context = await browser.newContext({ serviceWorkers: 'block' });
  try {
    const origin = await isolate(context);
    const other = await context.newPage();
    captureSession(other, origin);
    await loginGroup(other, origin, 'zhang');
    const mine = await request(other, 'hcm/my-scopes');
    expect(mine.items).toMatchObject([{ itemId: 'view', objectId: 'river' }]);
  } finally {
    await context.close();
  }
}

// 从用户整单入口撤销草稿，回读原角色，取消时不提交撤销。
async function editUser(page: Page) {
  await page.goto(new URL('/#/app/opm/user/list', page.url()).href);
  const row = page.locator('tr').filter({ hasText: '张三' }).first();
  const id = await row.getAttribute('rowid');
  expect(id).toBe('4');
  await page.locator('tr[rowid="4"]').getByTestId('edit').last().click();
  await expect(page.getByTestId('user-scopes')).toContainText('门店店长');
  await page.getByTestId('scope-revoke').click();
  const reason = page.getByTestId('user-reason');
  await reason.fill('撤销预演\n保持原权限');
  const cancel = page.getByTestId('cancel').filter({ visible: true });
  await cancel.click();
  await resume(page, cancel);
  await expect(reason).toHaveValue('撤销预演\n保持原权限');
}

// 内部预览确认区仍在同一活动层，放弃后不能产生第三笔写入。
async function discardUser(page: Page) {
  await page.getByTestId('save').filter({ visible: true }).click();
  await expect(page.getByTestId('user-impact')).toBeVisible();
  const cancel = page.getByTestId('cancel').filter({ visible: true });
  await cancel.click();
  await expect(page.getByTestId('drawer-continue')).toBeFocused();
  await page.getByTestId('drawer-discard-confirm').click();
  await expect(page.getByTestId('directory-body')).not.toBeVisible();
  const saved = await request(page, 'enterprise-users/editor?userId=4');
  expect(saved.assignments).toMatchObject([{ roleId: 5 }]);
}

// 已确认的授权不能因取消撤销草稿而改变。
async function verifyUserCancel(page: Page) {
  const userCalls = writes(page);
  await editUser(page);
  expect(userCalls).toEqual([]);
  await discardUser(page);
  expect(userCalls).toEqual(['/admin/v1/enterprise-users/editor/preview']);
}

// 明确启用带 DIRECT 政策及测试目录的全新隔离库，普通浏览器回归不触发。
test('B 负责人和店长两笔独立办理与重新登录', async ({ page }) => {
  test.skip(process.env.HR01_DIRECT_TEST !== '1', '仅限专用合成夹具');
  await prepareGrant(page);
  const calls = writes(page);
  await direct(page);
  expect(calls).toEqual([
    '/admin/v1/enterprise-org/intent/preview',
    '/admin/v1/enterprise-org/intent/apply',
  ]);
  await member(page);
  expect(calls).toEqual([
    '/admin/v1/enterprise-org/intent/preview',
    '/admin/v1/enterprise-org/intent/apply',
    '/admin/v1/enterprise-users/editor/preview',
    '/admin/v1/enterprise-users/editor/apply',
  ]);
  await verifyMember(page);
  await verifyUserCancel(page);
});

// 新增组织也会使用负责人候选，取消必须保持原有单步退出。
test('新增组织的负责人支持键盘选择和取消', async ({ page }) => {
  const calls = writes(page);
  await page.goto(new URL('/#/app/opm/org_unit', page.url()).href);
  await page.getByTestId('org-node-4').click();
  await page.getByTestId('org-add').click();
  const field = page.getByTestId('intent-leader');
  await candidate(page, field);
  const input = field.getByRole('combobox');
  await input.fill('张三');
  await expect(
    page.locator('.ant-select-item-option:visible').filter({ hasText: '张三' }),
  ).toBeVisible();
  await input.press('ArrowDown');
  await input.press('Enter');
  await expect(field).toContainText('张三');
  await page.getByTestId('intent-cancel').click();
  await expect(page.getByTestId('org-intent')).toHaveCount(0);
  expect(calls).toEqual([]);
});
