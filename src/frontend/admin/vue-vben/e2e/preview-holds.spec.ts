// 双人核准走查。会写入申请和授权，只能对临时副本运行，不能对日常预览运行。
import type { Browser, Page } from '@playwright/test';

import type { Session } from './preview/session';

import { randomUUID } from 'node:crypto';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { edit } from './holo-directory.tools';
import { guarded, items, preview, signIn } from './preview/session';

guarded();
// 每条要登录多个账号，并截电脑和手机两张图。
test.describe.configure({ mode: 'serial', timeout: 120_000 });

// 受让人、发起人和核准人各用一个虚构账号。
const people = {
  approver: 'manual_issuer',
  initiator: 'operator',
  recipient: 'sample_second',
};
const holds = 'enterprise-access/holds';
// 飞书里打开时的手机宽度。
const phone = { height: 844, width: 390 };

// 截图只放临时副本目录，手机宽度的文件名另加后缀。
async function shot(page: Page, name: string) {
  const { root } = await preview();
  const small = page.viewportSize()?.width === phone.width;
  const file = `${name}${small ? '-phone' : ''}.png`;
  await page.screenshot({ path: join(root, 'shots', file) });
}

// 同一步电脑和手机各留一张。手机上内容不能超出屏幕左右两边。
async function both(page: Page, name: string, field: string) {
  const size = page.viewportSize();
  await shot(page, name);
  await page.setViewportSize(phone);
  await page.getByTestId(field).scrollIntoViewIfNeeded();
  await page.waitForTimeout(600);
  const box = await page.getByTestId(field).boundingBox();
  expect(box?.x ?? -1, '手机上左侧被切掉').toBeGreaterThanOrEqual(0);
  expect(
    (box?.x ?? 0) + (box?.width ?? 999),
    '手机上右侧被切掉',
  ).toBeLessThanOrEqual(phone.width);
  await shot(page, name);
  if (size) await page.setViewportSize(size);
  await page.waitForTimeout(600);
}

// 只在明确指定临时副本时运行，防止误写日常预览。
test.beforeAll(async () => {
  const { root } = await preview();
  if (process.env.PER_HOLD_WALK !== '1' || !root.endsWith('g02walk'))
    throw new Error('只能对双人核准的临时副本运行');
});

// 下拉选项按可见文字选择。
async function choose(page: Page, field: string, text: string) {
  const box = page.getByTestId(field);
  await box.click();
  const menu = page.locator('.ant-select-dropdown:visible').last();
  await menu
    .locator('.ant-select-item-option-content')
    .filter({ hasText: text })
    .first()
    .click();
  await expect(menu).toBeHidden();
}

// 页面按北京时间填写，与运行机器的时区无关。
function local(ms: number) {
  return new Date(Date.now() + ms + 8 * 3_600_000).toISOString();
}

// 点一行里的动作。电脑是表格行，手机是清单条目，收在「更多」里的先展开。
async function act(page: Page, name: string, id: string) {
  const line = page
    .getByTestId('directory-page')
    .locator('tbody tr:visible, li.os-row:visible')
    .filter({ hasText: name })
    .first();
  await expect(line).toBeVisible();
  const action = line.locator(`[data-testid="${id}"]:visible`);
  if ((await action.count()) === 0) await line.getByTestId('row-more').click();
  await action.first().click();
}

// 管理员打开受让人的个人授权，申请一小时排班查看。
async function apply(page: Page, reason: string, store = '一店') {
  await act(page, '合成二店员', 'access-detail');
  await expect(page.getByTestId('access-current')).toBeVisible();
  await choose(page, 'direct-item', '排班查看');
  await choose(page, 'direct-object', store);
  await page.getByTestId('direct-until').fill(local(3_600_000).slice(0, 16));
  await page.getByTestId('direct-date-from').fill(local(0).slice(0, 10));
  await page.getByTestId('direct-date-to').fill(local(3_600_000).slice(0, 10));
  await page.getByTestId('direct-reason').fill(reason);
  await shot(page, '01b-filled');
  const checked = page.waitForResponse((r) => r.url().endsWith('/preview'));
  await page.getByTestId('direct-preview').click();
  const impact = await checked;
  expect(impact.status(), '预览状态码').toBe(200);
  // 确认之前就说明只会存为待核。
  await expect(page.getByTestId('direct-pending')).toBeVisible();
  await shot(page, '01c-pending');
  const done = page.waitForResponse((r) => r.url().endsWith('/apply'));
  await page.getByTestId('direct-confirm').click();
  const reply = await done;
  return { body: await reply.json(), status: reply.status() };
}

// 找到受让人所在的用户行。
async function find(page: Page, text: string) {
  const search = page.getByPlaceholder(/搜索|姓名|用户名/).first();
  await search.fill(text);
  await search.press('Enter');
  await expect(page.getByText(text).first()).toBeVisible();
  await page.waitForTimeout(800);
}

// 受让人名下生效的授权条数，以及本人重新登录后能进入的账套数。
async function granted(browser: Browser) {
  const admin = await signIn(await browser.newPage(), people.initiator);
  const users = await admin.call(
    `users?page=1&pageSize=50&query=${people.recipient}`,
  );
  const user = items<{ id: number; username: string }>(users).find(
    (row) => row.username === people.recipient,
  );
  const panel = await admin.call(`enterprise-access/panel?userId=${user?.id}`);
  expect(panel.status).toBe(200);
  const own = await signIn(await browser.newPage(), people.recipient);
  return {
    books: items(await own.call('books')).length,
    grants: (panel.body as { direct?: unknown[] }).direct?.length ?? 0,
  };
}

// 核准人要先是系统管理员。名单里没有这个人时页面不提供增设，这里直接失败并说明原因。
test('先在用户管理增设第二位系统管理员', async ({ browser }) => {
  const second = await signIn(await browser.newPage(), people.approver);
  const ready = await second.call(holds);
  if (ready.status === 200) return;
  const admin = await signIn(await browser.newPage(), people.initiator);
  const { page } = admin;
  await admin.visit('opm/user/list');
  await find(page, people.approver);
  await edit(page, people.approver);
  const add = page.locator('[data-admin=ADD]');
  await expect(add, '已核实人员名单里没有第二位管理员').toBeVisible();
  await add.click();
  await page.getByTestId('admin-until').fill(local(86_400_000).slice(0, 16));
  await page.getByTestId('user-reason').fill('增设第二位系统管理员');
  await page.getByTestId('save').click();
  const done = page.waitForResponse((r) => r.url().endsWith('/apply'));
  await page.getByTestId('user-confirm').click();
  const reply = await done;
  expect(reply.status()).toBe(200);
  // 增设后本人重新登录才有核准资格。
  const again = await signIn(await browser.newPage(), people.approver);
  const list = await again.call(holds);
  expect(list.status).toBe(200);
});

test('提交后只存待核，申请人自己不能核准', async ({ browser }) => {
  const before = await granted(browser);
  const admin = await signIn(await browser.newPage(), people.initiator);
  // 先放弃上次中断时留下的申请，清单从零开始。
  const left = await admin.call(holds);
  for (const { id } of (left.body as { items?: { id: string }[] }).items ?? [])
    await admin.call(`${holds}/drop`, { id });
  await admin.visit('opm/user/list');
  await find(admin.page, '合成二店员');
  await shot(admin.page, '01-users');
  const out = await apply(admin.page, '支援一店');
  expect(out.status).toBe(409);
  expect(out.body.reason).toBe('GRANT_HELD');
  await expect(admin.page.getByTestId('direct-held')).toBeVisible();
  await both(admin.page, '02-held', 'direct-held');
  // 待核期间受让人没有多出任何权限。
  expect(await granted(browser)).toEqual(before);
  // 申请人能看到清单，但核准按钮不可用，直接调接口也拒绝。
  await admin.page.getByTestId('direct-dismiss').click();
  await expect(admin.page.getByTestId('holds-open')).toHaveText(/1$/);
  await admin.page.getByTestId('holds-open').click();
  const row = admin.page.getByTestId('hold-row');
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('这份申请是你提交的');
  await expect(row.getByTestId('hold-approve')).toBeDisabled();
  await both(admin.page, '03-own', 'holds-drawer');
  const list = await admin.call(holds);
  const [item] = (list.body as { items: { id: string; userId: number }[] })
    .items;
  const forged = await admin.call(`${holds}/approve`, {
    id: item?.id,
    independent: true,
    proof: 'self-1',
    userId: item?.userId,
  });
  expect(forged.status).toBe(403);
});

test('另一位管理员核准后才生效', async ({ browser }) => {
  const before = await granted(browser);
  const admin = await signIn(await browser.newPage(), people.approver);
  await admin.visit('opm/user/list');
  await admin.page.getByTestId('holds-open').click();
  await expect(admin.page.getByTestId('hold-row')).toBeVisible();
  await both(admin.page, '04-list', 'holds-drawer');
  await admin.page.getByTestId('hold-approve').click();
  await both(admin.page, '05-fill', 'holds-drawer');
  // 手机宽度下也要能看完并填写。
  await admin.page.setViewportSize(phone);
  await admin.page.waitForTimeout(600);
  await admin.page.getByTestId('hold-proof').fill('WALK-1');
  await admin.page.getByTestId('hold-independent').click();
  // 填过内容再返回要先问，继续填写时内容都在。
  await admin.page.getByTestId('hold-back').click();
  await expect(admin.page.getByTestId('drawer-discard')).toBeVisible();
  await shot(admin.page, '05b-leave');
  await admin.page.getByTestId('drawer-continue').click();
  await expect(admin.page.getByTestId('hold-proof')).toHaveValue('WALK-1');
  await admin.page.getByTestId('hold-next').click();
  await admin.page.setViewportSize({ height: 900, width: 1440 });
  await admin.page.waitForTimeout(600);
  await both(admin.page, '06-review', 'holds-drawer');
  await admin.page.setViewportSize(phone);
  await admin.page.waitForTimeout(600);
  // 抽屉固定在右侧，超出屏幕时不会出现横向滚动，要直接核对左边界。
  const box = await admin.page.getByTestId('holds-drawer').boundingBox();
  expect(box?.x ?? -1, '手机上抽屉左侧被切掉').toBeGreaterThanOrEqual(0);
  const done = admin.page.waitForResponse((r) =>
    r.url().endsWith('/holds/approve'),
  );
  await admin.page.getByTestId('hold-confirm').click();
  const approved = await done;
  expect(approved.status()).toBe(200);
  await expect(admin.page.getByTestId('holds-empty')).toBeVisible();
  await shot(admin.page, '07-approved');
  const after = await granted(browser);
  expect(after.grants).toBe(before.grants + 1);
  expect(after.books).toBe(1);
});

test('手机上提交后放弃，不授予权限，也不能再核准', async ({ browser }) => {
  const before = await granted(browser);
  const admin = await signIn(await browser.newPage(), people.initiator);
  // 提交、查看清单和放弃都在手机宽度下完成。
  await admin.page.setViewportSize(phone);
  await admin.visit('opm/user/list');
  await find(admin.page, '合成二店员');
  const out = await apply(admin.page, '临时代班', '二店');
  expect(out.body.reason).toBe('GRANT_HELD');
  await shot(admin.page, '08a-held');
  await admin.page.getByTestId('direct-dismiss').click();
  await admin.page.getByTestId('holds-open').click();
  const list = await admin.call(holds);
  const [item] = (list.body as { items: { id: string; userId: number }[] })
    .items;
  await admin.page.getByTestId('hold-drop').click();
  await shot(admin.page, '08-drop');
  await admin.page.getByTestId('hold-drop-confirm').click();
  await expect(admin.page.getByTestId('holds-empty')).toBeVisible();
  // 已放弃的申请，另一位管理员直接调接口也不能核准。
  const other = await signIn(await browser.newPage(), people.approver);
  const late = await other.call(`${holds}/approve`, {
    id: item?.id,
    independent: true,
    proof: 'late-1',
    userId: item?.userId,
  });
  expect([404, 409]).toContain(late.status);
  expect(await granted(browser)).toEqual(before);
});

// 依次预览和确认一次角色变更，版本号取预览给的。
async function settle(admin: Session, path: string, input: object) {
  const body = { ...input, requestKey: randomUUID() };
  const shown = await admin.call(`${path}/preview`, body);
  expect(shown.status, '角色变更预览').toBe(200);
  const { guardVersion } = shown.body as { guardVersion: string };
  const done = await admin.call(`${path}/apply`, { ...body, guardVersion });
  expect(done.status, '角色变更确认').toBe(200);
  return done.body as { id: number };
}

// 造数里的角色都没有授权上限，选不到对象。建一个能授权排班查看的角色，重跑时沿用。
async function scopedRole(admin: Session) {
  const name = '走查排班员';
  const code = 'hold-walk';
  const path = 'enterprise-roles';
  const known = await admin.call(`${path}?query=${code}`);
  if (items(known).length > 0) return name;
  const { id } = await settle(admin, path, {
    action: 'CREATE',
    code,
    description: '待核走查',
    name,
  });
  const view = await admin.call(`${path}/template?roleId=${id}`);
  const { revision, role } = view.body as {
    revision: string;
    role: { version: string };
  };
  // 只放一个事项和一家门店，六小时后到期。
  const until = new Date(Date.now() + 6 * 3_600_000).toISOString();
  const rule = { bookId: '1', itemId: 'view', objectIds: ['a'] };
  await settle(admin, `${path}/template`, {
    action: 'EDIT',
    expectedVersion: role.version,
    reason: '待核走查',
    revision,
    roleId: id,
    rules: [{ ...rule, sourceVersion: 'v1', until }],
  });
  const enable = { action: 'ENABLE', expectedVersion: '2', id };
  await settle(admin, path, enable);
  return name;
}

// 用户编辑把资料和授权放在一次提交里，缺核准件时整笔没有办理。
test('用户编辑缺核准件时写明没有办理，已填内容还在', async ({ browser }) => {
  const admin = await signIn(await browser.newPage(), people.initiator);
  const { page } = admin;
  const role = await scopedRole(admin);
  await admin.visit('opm/user/list');
  await find(page, '合成二店员');
  await edit(page, '合成二店员');
  // 只给一个对象、一小时。
  await choose(page, 'user-scope-role', role);
  await page.getByTestId('user-scope-add').click();
  const until = local(3_600_000).slice(0, 19);
  await page.getByTestId('user-scope-until').fill(until);
  await page.locator('[data-object]:visible').first().click();
  await page.getByTestId('user-reason').fill('支援一店');
  const checked = page.waitForResponse((r) =>
    r.url().endsWith('/enterprise-users/editor/preview'),
  );
  await page.getByTestId('save').click();
  const refused = await checked;
  expect(refused.status()).toBe(409);
  const reply = await refused.json();
  expect(reply.reason).toBe('GRANT_UNAPPROVED');
  // 不能写成已存为待核，也不能让人刷新后重填。
  await expect(page.getByTestId('user-issue')).toContainText('没有办理');
  await expect(page.getByTestId('user-held')).toHaveCount(0);
  await expect(page.getByTestId('user-reason')).toHaveValue('支援一店');
  await expect(page.getByTestId('user-scope-until')).toHaveValue(until);
  await page.getByTestId('user-issue').scrollIntoViewIfNeeded();
  await both(page, '09-editor', 'user-issue');
  const list = await admin.call(holds);
  expect((list.body as { items?: unknown[] }).items ?? []).toHaveLength(0);
});

test('不是管理员的人看不到入口，也不能读清单', async ({ browser }) => {
  for (const name of ['sample_employee', 'reviewer_plain', 'sample_store']) {
    const user = await signIn(await browser.newPage(), name);
    await expect(user.page.getByTestId('holds-open')).toHaveCount(0);
    const reply = await user.call(holds);
    expect(reply.status, name).toBe(403);
  }
});
