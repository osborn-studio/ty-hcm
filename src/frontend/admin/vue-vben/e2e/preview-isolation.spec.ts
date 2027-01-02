// 角色隔离。每条同时核对页面和接口响应，响应按字段名和合成样本值双重比对。
import type { Page } from '@playwright/test';

import type { Mark } from './preview/sensitive';
import type { Reply, Session } from './preview/session';

import { randomUUID } from 'node:crypto';

import { expect, test } from '@playwright/test';

import { button } from './personnel/browser';
import { fresh } from './personnel/retest';
// 比对规则和会话工具只在预览用例内共用。
import {
  bank,
  identity,
  leaks,
  others,
  pay,
  people,
  photo,
  remark,
  second,
} from './preview/sensitive';
// 登录、直接调接口和状态码核对。
import {
  answered,
  applicant,
  cardPhoto,
  clean,
  guarded,
  items,
  quiet,
  refused,
  signIn,
} from './preview/session';

// 桌面浏览器，关闭截图、录像和回放。
guarded();

// 各列表和工作台共用的定位字段。
interface Row {
  caseId: string; // 原单编号
  employeeName?: string; // 有权时才有的姓名
  generation?: number; // 待办代次
  revision?: number; // 工作台给出的修订号
  version: string; // 办理版本
}

// 门店负责人不能看到的全部内容。
const hidden = [identity, bank, pay, photo, remark];

// 工资组只给 HR 和审批人，待入职员工看不到。
const group: Mark = {
  keys: ['payGroup'],
  label: '工资组',
  sample: /合成月薪组/, // 夹具里的工资组名
};

// 名册各页签和三种单据列表，参数与页面一致。第一条用来证明确实读到了人。
const lists: [string, object][] = [
  ['enterprise-personnel-daily/list', { page: 1, size: 100, tab: 'ACTIVE' }],
  ['enterprise-personnel-daily/list', { page: 1, size: 100, tab: 'PENDING' }],
  ['enterprise-personnel-daily/list', { page: 1, size: 100, tab: 'EXITED' }],
  ['enterprise-personnel/entries/list', { page: 1, pageSize: 100 }],
  ['enterprise-personnel/moves/list', { page: 1, pageSize: 100 }],
  ['enterprise-personnel/exits/list', { page: 1, pageSize: 100 }],
];

// 依次调用，避免占满后端的并发名额后把限流当成拒绝。
async function sweep(session: Session) {
  const replies: Reply[] = [];
  for (const [path, body] of lists) {
    const reply = await session.call(path, body);
    replies.push(reply);
  }
  return replies;
}

// 列表要么给出裁剪后的结果，要么明确拒绝，不接受其他状态。
function settled(replies: Reply[]) {
  for (const reply of replies) answered(reply, [200, 403]);
}

// 经办 HR 按姓名取得原单，供别的角色试探。
async function locate(hr: Session, name: string) {
  const reply = await hr.call('enterprise-personnel/entries/list', {
    keyword: name,
    page: 1,
    pageSize: 20,
  });
  const [row] = items<Row>(reply);
  if (!row) throw new Error('经办 HR 没有找到样本原单');
  return row.caseId;
}

// 固定列和主表分开渲染，按同一行号找操作按钮。
async function operate(page: Page, name: string, action: RegExp) {
  const row = page.locator('tr[rowid]').filter({ hasText: name }).first();
  await expect(row).toBeVisible();
  const id = await row.getAttribute('rowid');
  await page
    .locator(`tr[rowid="${id}"]`)
    .getByRole('button', { name: action })
    .first()
    .click();
}

// 一店有两种负责人：兼到岗确认的，和只有查看权的纯店长。名册上的要求相同。
for (const user of ['reviewer_store', 'sample_store']) {
  test(`角色隔离 ISO-01 ${user} 看名册和详情`, async ({ page }) => {
    const store = await signIn(page, user);
    await store.visit('personnel');
    await button(page, '合成上级').first().click();
    await expect(
      page.getByText('员工详情', { exact: true }).last(),
    ).toBeVisible();
    await page.waitForLoadState('networkidle');
    // 名册和详情的响应都在内，不只看页面有没有画出来。
    clean(await store.received(), [second, ...hidden]);
    await quiet(page, [second, ...hidden]);
  });

  test(`角色隔离 ISO-02 ${user} 直接调列表接口`, async ({ page }) => {
    const store = await signIn(page, user);
    const replies = await sweep(store);
    settled(replies);
    // 先证明读到了一店的人，空名单不能当作隔离通过。
    expect(leaks(replies[0]?.body, [people]).length).toBeGreaterThan(0);
    clean(replies, [second, ...hidden]);
  });
}

test('角色隔离 ISO-03 二店负责人看不到一店的人', async ({ page }) => {
  const other = await signIn(page, 'reviewer_receiver');
  const replies = await sweep(other);
  settled(replies);
  // 先证明读到了二店的人，再确认一店的人一个都没有。
  expect(leaks(replies[0]?.body, [second]).length).toBeGreaterThan(0);
  clean(replies, [people, ...hidden]);
  await other.visit('personnel');
  await quiet(page, [people]);
  clean(await other.received(), [people]);
});

test('角色隔离 ISO-04 一店负责人看不到二店的人', async ({ page }) => {
  const query = { page: 1, search: '合成二店员', size: 20, tab: 'ALL' };
  const path = 'enterprise-personnel-daily/list';
  // 经办 HR 能查到，才说明样本确实存在。
  await fresh(page, async (p) => {
    const hr = await signIn(p, 'unified_member');
    expect(items(await hr.call(path, query)).length).toBeGreaterThan(0);
  });
  const store = await signIn(page, 'reviewer_store');
  const reply = await store.call(path, query);
  // 一店负责人本来就能查名册，必须正常返回，只是没有这个人。
  answered(reply, [200]);
  expect(items(reply)).toHaveLength(0);
});

test('角色隔离 ISO-05 无人事权限的同事什么都看不到', async ({ page }) => {
  const plain = await signIn(page, 'reviewer_plain');
  for (const path of ['personnel', 'personnel/entry', 'workbench/pending']) {
    await plain.visit(path);
    await quiet(page, [people, ...hidden]);
  }
  clean(await plain.received(), [people, ...hidden]);
  answered(await plain.call('enterprise-personnel/capabilities'), [403]);
  for (const reply of await sweep(plain)) refused(reply);
  // 没有任何业务范围就没有账套，工作台接口同样拒绝，也不带单据。
  const desk = await plain.call('enterprise-personnel/approvals/desk', {});
  refused(desk);
  expect(items(desk)).toHaveLength(0);
});

test('角色隔离 ISO-06 审批人看不到银行卡', async ({ page }) => {
  const checker = await signIn(page, 'independent_checker');
  await checker.visit('workbench/pending');
  await operate(page, '合成待批员', /处\s*理/);
  // 证件照取完才显示按钮，几个浏览器同时跑时会超过默认的五秒。
  await expect(button(page, '同意')).toBeVisible({ timeout: 20_000 });
  await page.waitForLoadState('networkidle');
  // 只允许出现“已核验”的结论，卡号、开户行、持卡人和卡照都不行。
  const replies = await checker.received();
  const read = replies.filter((reply) => /-verify\/read$/.test(reply.path));
  expect(read.length, '没有读到审批资料').toBeGreaterThan(0);
  clean(replies, [bank]);
  await quiet(page, [bank]);
});

// 取这个账号在某个用途下实际拿到的照片编号，按材料类别挑选。
async function original(
  session: Session,
  caseId: string,
  purpose: string,
  category: RegExp,
) {
  const detail = await session.call('enterprise-personnel-verify/read', {
    caseId,
    purpose,
  });
  const files = (
    detail.body as {
      originals?: { assetId: string; category: string; edition: string }[];
    }
  ).originals;
  const file = files?.find((row) => category.test(row.category));
  if (!file) throw new Error('这个账号没有拿到这类照片的编号');
  return { assetId: file.assetId, caseId, edition: file.edition };
}

// 由经办 HR 查出原单编号，查完即退出。
async function found(page: Page, name: string) {
  let caseId = '';
  await fresh(page, async (p) => {
    caseId = await locate(await signIn(p, 'unified_member'), name);
  });
  return caseId;
}

// 审批原件和到岗原件走两个接口，分别试探。
for (const [user, name, purpose, path] of [
  ['independent_checker', '合成待批员', 'APPROVAL', 'original/view'],
  ['reviewer_store', '合成待岗员', 'ARRIVAL', 'material/view'],
] as const) {
  test(`角色隔离 ISO-07 ${user} 用编号取不到卡照片`, async ({ page }) => {
    const caseId = await found(page, name);
    const session = await signIn(page, user);
    const view = `enterprise-personnel-verify/${path}`;
    // 同一账号用同一接口能打开证件照，才说明卡照是因为没有权限。
    const shown = await original(session, caseId, purpose, /^ID_/);
    answered(await session.call(view, shown), [200]);
    // 卡照编号由造数直接给出。按无权或找不到拒绝都可以，不能给照片。
    const reply = await session.call(view, await cardPhoto(caseId));
    answered(reply, [403, 404]);
    clean([reply], [bank]);
  });
}

/** 只管到岗的人登录后打开待到岗单。只看查验页，不点已到岗。 */
async function arrivalView(page: Page) {
  const arrival = await signIn(page, 'sample_arrival');
  await arrival.visit('personnel/entry');
  await operate(page, '合成待岗员', /确认到岗/);
  await expect(page.getByText('实际到岗日期')).toBeVisible();
  await page.waitForLoadState('networkidle');
  return arrival;
}

// 同时有经办权的账号本来就能在名册看到工资组，不能用来证明这一条。
test('角色隔离 ISO-08 到岗确认人看不到银行卡和工资', async ({ page }) => {
  const arrival = await arrivalView(page);
  // 从登录起收到的全部响应都要查，不只是这张单。
  clean(await arrival.received(), [bank, pay]);
  await quiet(page, [bank, pay]);
});

// 隔离之外也要能办事。没有发起权的人，曾因按钮查询被拒而整页空白。
test('角色隔离 ISO-17 只管到岗的人看得到待到岗单', async ({ page }) => {
  const arrival = await arrivalView(page);
  clean(await arrival.received(), [bank, pay]);
  await quiet(page, [bank, pay]);
});

test('角色隔离 ISO-09 到岗确认人办完后看不到单据', async ({ page }) => {
  const name = '合成异动员';
  let caseId = '';
  await fresh(page, async (p) => {
    caseId = await locate(await signIn(p, 'unified_member'), name);
  });
  // 这张入职单早已办完，只管到岗的人不能再读单据和证件。
  const arrival = await signIn(page, 'sample_arrival');
  const detail = { caseId, purpose: 'ARRIVAL' };
  refused(await arrival.call('enterprise-personnel-verify/read', detail));
  // 本店的单已办结，按“状态已变化”拒绝也可以，但不能带出任何资料。
  const history = await arrival.call('enterprise-personnel-arrival/detail', {
    caseId,
  });
  answered(history, [403, 409]);
  clean([history], hidden);
  await arrival.visit('personnel/entry');
  await expect(page.getByText(name, { exact: true })).toHaveCount(0);
});

test('角色隔离 ISO-10 待入职员工只能看自己的单', async ({ page }) => {
  let caseId = '';
  await fresh(page, async (p) => {
    caseId = await locate(await signIn(p, 'unified_member'), '合成待岗员');
  });
  const self = await signIn(page, await applicant());
  await expect(button(page, '去填写')).toBeVisible();
  await button(page, '去填写').click();
  await page.waitForLoadState('networkidle');
  // 本人可以看自己的工资，但看不到工资组和别人。
  clean(await self.received(), [others, group]);
  await quiet(page, [others, group]);
  // 别人的单号按找不到处理，不透露单据是否存在。这是本人入职接口的约定。
  answered(await self.call('my-entry/read', { caseId }), [404]);
  // 待入职专号在 HR 接口上等同没登录。
  for (const reply of await sweep(self)) answered(reply, [401]);
});

// 打开网址后，对应接口真正给出数据的次数。
async function opened(session: Session, path: string, api: string) {
  await session.visit(path);
  const replies = await session.received();
  return replies.filter(
    (reply) => reply.path.includes(api) && reply.status === 200,
  ).length;
}

// 直接改网址。每行是账号、网址、只有进了页面才会出现的文字、对应接口。
for (const [user, path, text, api] of [
  ['independent_checker', 'personnel', '已离职', '-daily/'],
  ['independent_checker', 'personnel/entry', '发起入职', '/entries/'],
  ['reviewer_store', 'roles/personnel-fields', '给哪里设置', '-fields/'],
  ['reviewer_store', 'personnel/exit', '办理离职', '/exits/'],
  ['applicant', 'personnel', '已离职', '-daily/'],
] as const) {
  test(`角色隔离 ISO-11 ${user} 改网址到 ${path}`, async ({ page }) => {
    // 先由经办 HR 证明文字和接口都对得上，否则“没看到”说明不了问题。
    await fresh(page, async (p) => {
      const hr = await signIn(p, 'unified_member');
      expect(await opened(hr, path, api)).toBeGreaterThan(0);
      const mark = p.getByText(text, { exact: true }).first();
      await expect(mark).toBeVisible();
    });
    const name = user === 'applicant' ? await applicant() : user;
    const session = await signIn(page, name);
    // 页面没画出来但接口给了数据，同样算失败。
    expect(await opened(session, path, api)).toBe(0);
    await expect(page.getByText(text, { exact: true })).toHaveCount(0);
  });
}

// 在用户管理里找到目标账号。列表分页，最多翻三页。
async function account(page: Page, user: string) {
  const admin = await signIn(page, 'operator');
  await admin.visit('opm/user/list');
  const target = page.locator('tr[rowid]:visible').filter({ hasText: user });
  await expect(page.locator('tr[rowid]:visible').first()).toBeVisible();
  for (const n of ['2', '3']) {
    if (await target.first().isVisible()) break;
    await page.getByText(n, { exact: true }).last().click();
    await page.waitForLoadState('networkidle');
  }
  // 打开后核对登录名，防止停错人。
  const id = await target.first().getAttribute('rowid');
  await page.locator(`tr[rowid="${id}"]`).getByTestId('edit').last().click();
  await expect(
    page.getByTestId('field-username').locator('input').first(),
  ).toHaveValue(user);
}

// 停用或启用，预检后再确认，原因写明是隔离验收。
async function toggle(page: Page, user: string, action: 'DISABLE' | 'ENABLE') {
  await account(page, user);
  await page.locator(`[data-identity="${action}"]`).first().click();
  await page.getByTestId('user-reason').fill('虚构数据隔离验收');
  await page.getByTestId('save').first().click();
  await page.getByTestId('user-confirm').first().click();
  await expect(page.getByTestId('user-confirm')).toHaveCount(0);
}

// 唯一改数据的一条。只动虚构账号，结束时一定启用回来。
test('角色隔离 ISO-12 停用账号后旧会话立即失效', async ({ page }) => {
  const user = 'reviewer_plain';
  const old = await signIn(page, user);
  answered(await old.call('me'), [200]);
  // 选没有业务授权的账号，停用再启用不会丢掉别的样本授权。
  await fresh(page, (p) => toggle(p, user, 'DISABLE'));
  try {
    answered(await old.call('me'), [401]);
    const reply = await old.call('enterprise-personnel/capabilities');
    answered(reply, [401]);
    await page.reload();
    await expect(page).toHaveURL(/\/auth\/login/);
  } finally {
    await fresh(page, (p) => toggle(p, user, 'ENABLE'));
  }
});

// 按姓名查工作台某一页签，只返回本人可见的单。
async function desk(session: Session, tab: string, keyword: string) {
  const path = 'enterprise-personnel/approvals/desk';
  const query = { keyword, page: 1, pageSize: 20, tab };
  return items<Row>(await session.call(path, query));
}

test('角色隔离 ISO-13 经办人不能审批自己的单', async ({ page }) => {
  const name = '合成待批员';
  const hr = await signIn(page, 'unified_member');
  const [own] = await desk(hr, 'mine', name);
  if (!own) throw new Error('经办 HR 没有找到自己发起的待批单');
  // 本人待办里不能有这张单，页面也没有处理入口。
  const todo = await desk(hr, 'pending', name);
  expect(todo.some((row) => row.caseId === own.caseId)).toBe(false);
  await hr.visit('workbench/pending');
  await expect(page.getByText(name, { exact: true })).toHaveCount(0);
  // 只做预览，不写入。已有后端测试要求这里返回 403。
  const attempt = await hr.call('enterprise-personnel/approvals/preview', {
    action: 'APPROVE',
    caseId: own.caseId,
    expectedVersion: own.version,
    generation: own.generation,
    revisionNo: String(own.revision),
  });
  answered(attempt, [403]);
});

test('角色隔离 ISO-14 一店负责人不能导出工资组', async ({ page }) => {
  const store = await signIn(page, 'reviewer_store');
  const query = { page: 1, size: 20, tab: 'ACTIVE' };
  const list = await store.call('enterprise-personnel-daily/list', query);
  const { day, snapshot } = list.body as { day: string; snapshot: string };
  // 沿用本人刚取得的名单版本，排除版本过期造成的拒绝。
  const order = await store.call('enterprise-personnel-daily/export', {
    ...query,
    day,
    fields: ['name', 'payGroup'],
    requestId: randomUUID(),
    snapshot,
  });
  answered(order, [403]);
});

test('角色隔离 ISO-15 纯店长打开待到岗单看不到证件照片', async ({ page }) => {
  const name = '合成待岗员';
  const view = 'enterprise-personnel-verify/material/view';
  const caseId = await found(page, name);
  let target = { assetId: '', caseId, edition: '' };
  // 经办 HR 用同一个编号能打开，才说明后面的拒绝是因为没有权限。
  await fresh(page, async (p) => {
    const hr = await signIn(p, 'unified_member');
    target = await original(hr, caseId, 'ARRIVAL', /^ID_/);
    answered(await hr.call(view, target), [200]);
  });
  const store = await signIn(page, 'sample_store');
  // 到岗查验、单据详情、到岗进度和照片原件都不能打开。
  for (const [path, body] of [
    ['enterprise-personnel-verify/read', { caseId, purpose: 'ARRIVAL' }],
    ['enterprise-personnel-verify/read', { caseId, purpose: 'DETAIL' }],
    ['enterprise-personnel-arrival/detail', { caseId }],
    [view, target],
  ] as const) {
    const reply = await store.call(path, body);
    refused(reply);
    clean([reply], hidden);
  }
  // 纯店长没有入职入口。直接改网址进去，也看不到这个人和任何证件内容。
  await store.visit('personnel/entry');
  await expect(page.getByText(name, { exact: true })).toHaveCount(0);
  clean(await store.received(), hidden);
  await quiet(page, hidden);
});

test('角色隔离 ISO-16 双角色的两项权限不能拼起来用', async ({ page }) => {
  let caseId = '';
  await fresh(page, async (p) => {
    caseId = await locate(await signIn(p, 'unified_member'), '合成待岗员');
  });
  // 这个人能看一店名册，能确认二店到岗，两项都不能用到另一家店。
  const dual = await signIn(page, 'sample_dual');
  const replies = await sweep(dual);
  settled(replies);
  expect(leaks(replies[0]?.body, [people]).length).toBeGreaterThan(0);
  clean(replies, [second, ...hidden]);
  // 一店的待到岗单要有一店的到岗确认权才能查验。
  const detail = { caseId, purpose: 'ARRIVAL' };
  refused(await dual.call('enterprise-personnel-verify/read', detail));
  refused(await dual.call('enterprise-personnel-arrival/detail', { caseId }));
});
