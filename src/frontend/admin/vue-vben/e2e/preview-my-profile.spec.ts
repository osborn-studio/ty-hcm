// 「我的资料」只给本人看基本资料。断言按约定逐项核对，不放宽。
// 接口与字段以 plans/203216/access/permissions.md 第 5 节和附录 C 为准。
import type { Page } from '@playwright/test';

import type { Session } from './preview/session';

import { expect, test } from '@playwright/test';

import { fresh } from './personnel/retest';
// 与角色隔离共用同一套比对规则和会话工具。
import {
  bank,
  identity,
  leaks,
  names,
  others,
  pay,
  photo,
  remark,
} from './preview/sensitive';
// 登录、直接调接口和状态码核对。
import {
  answered,
  applicant,
  guarded,
  items,
  preview,
  quiet,
  refused,
  signIn,
} from './preview/session';

// 桌面浏览器，关闭截图、录像和回放。
guarded();

// 设计中的只读接口，没有任何参数。
const path = 'hcm/my-profile';

// 本人页一律不能出现的内容，字段名出现就算失败。
const hidden = [identity, bank, pay, photo, remark];

// 每份在职工作必有的字段。上级没有设置时可以不返回。
const required = [
  'company',
  'department',
  'hiredOn',
  'jobs',
  'linked',
  'name',
  'position',
  // 以下是工作本身的说明。
  'relation',
  'staffNo',
  'status',
  'store',
];
const allowed = new Set(['supervisor', ...required]);

// 响应里本人工作的最小结构。
interface Profile {
  jobs?: { staffNo?: string }[]; // 每家公司一组
  linked?: boolean; // 账号是否对上员工档案
}

// 一店的普通在职员工，只有账号和本人档案，没有任何人事权限。
const employee = { name: '合成在职员', user: 'sample_employee' };

// 读取本人资料，读不到就不往下判断。
async function own(session: Session) {
  const reply = await session.call(path);
  answered(reply, [200]);
  return reply.body as Profile;
}

// 由经办 HR 取得另一位员工的工号，供普通员工试探。
async function colleague(page: Page) {
  const hr = await signIn(page, 'unified_member');
  const query = { page: 1, search: '合成上级', size: 20, tab: 'ACTIVE' };
  const reply = await hr.call('enterprise-personnel-daily/list', query);
  const [row] = items<{ fields: { staffNo?: string } }>(reply);
  if (!row?.fields.staffNo) throw new Error('没有找到另一位员工的工号');
  return row.fields.staffNo;
}

test('我的资料 MYP-01 普通员工只看到自己', async ({ page }) => {
  const { name, user } = employee;
  const session = await signIn(page, user);
  await session.visit('my-profile');
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  await quiet(page, [others, ...hidden]);
  // 只读，没有修改、导出和下载。
  for (const action of ['修改', '编辑', '保存', '导出', '下载'])
    await expect(page.getByRole('button', { name: action })).toHaveCount(0);
  const replies = await session.received();
  expect(replies.some((reply) => reply.path === path)).toBe(true);
});

test('我的资料 MYP-02 响应字段与白名单一致', async ({ page }) => {
  const session = await signIn(page, employee.user);
  const body = await own(session);
  expect(body.linked).toBe(true);
  expect(body.jobs?.length).toBeGreaterThan(0);
  // 空值也算泄露，所以按字段名严格比对。
  expect(leaks(body, hidden, true)).toEqual([]);
  const found = new Set(names(body));
  expect([...found].filter((key) => !allowed.has(key))).toEqual([]);
  expect([...found]).toEqual(expect.arrayContaining(required));
});

test('我的资料 MYP-03 带别人的编号直接报参数错误', async ({ page }) => {
  let staffNo = '';
  await fresh(page, async (p) => {
    staffNo = await colleague(p);
  });
  const session = await signIn(page, employee.user);
  const mine = await own(session);
  expect(mine.jobs?.some((job) => job.staffNo === staffNo)).toBe(false);
  // 样本应是另一个人。编号、工号和单号都不接受，也不能悄悄忽略。
  for (const key of ['caseId', 'employmentNo', 'personId', 'staffNo'])
    answered(await session.call(`${path}?${key}=${staffNo}`), [400]);
});

test('我的资料 MYP-04 普通员工看不到任何同事', async ({ page }) => {
  const session = await signIn(page, employee.user);
  const query = { page: 1, size: 20, tab: 'ALL' };
  refused(await session.call('enterprise-personnel-daily/list', query));
  const entry = 'enterprise-personnel/capabilities';
  answered(await session.call(entry), [403]);
  // 直接改网址也进不了花名册。
  await session.visit('personnel');
  await expect(page.getByText('已离职', { exact: true })).toHaveCount(0);
  await quiet(page, [others]);
});

test('我的资料 MYP-05 没登录和待入职专号不能用', async ({ page, request }) => {
  const { origin } = await preview();
  const url = `${origin}/admin/v1/${path}`;
  const anonymous = await request.get(url, { maxRedirects: 0 });
  expect(anonymous.status()).toBe(401);
  // 待入职员工只有自己的入职单，没有这个菜单。
  const self = await signIn(page, await applicant());
  answered(await self.call(path), [401, 403, 404]);
  await expect(page.getByText('我的资料', { exact: true })).toHaveCount(0);
});

test('我的资料 MYP-06 没有档案的账号只看到提示', async ({ page }) => {
  // 这个账号对上了人，但这个人从来没有入职建档。
  const session = await signIn(page, 'reviewer_plain');
  const body = await own(session);
  expect(body.linked).toBe(false);
  expect(body.jobs ?? []).toHaveLength(0);
  // 提示不说明原因，也不能当成系统错误。
  await session.visit('my-profile');
  await expect(page.getByText('还没有对应的员工档案')).toBeVisible();
  await quiet(page, [others]);
});
