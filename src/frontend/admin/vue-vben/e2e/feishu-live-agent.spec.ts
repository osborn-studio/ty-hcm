// AI 工具接入全流程联调：真实的命令行、页面、后端和 PostgreSQL，全部是虚构数据。
// 环境与飞书联调相同，用 e2e/feishu-live/run.sh 准备和运行。
// 命令行给短码，本人在网页上允许，再用命令行和 MCP 查询，最后撤销。
// 每条用例结束时查一遍：令牌、短码和凭据没有留在日志、数据库、浏览器里，没有外部请求。
import type { Page } from '@playwright/test';

import type { Device, Size } from './feishu-live/device';
import type { Person } from './feishu-live/feishu';
import type { Live } from './feishu-live/live';
import type { Reply } from './feishu-live/terminal';

import { expect } from '@playwright/test';

import { origin } from './feishu-live/backend';
import {
  both,
  button,
  byPassword,
  choose,
  editUser,
  shot,
  submit,
  test,
} from './feishu-live/live';
import { Terminal } from './feishu-live/terminal';
// 敏感内容与预览用例共用同一套标记。
import {
  bank,
  identity,
  leaks,
  others,
  pay,
  photo,
  remark,
  second,
} from './preview/sensitive';

const employee = 'sample_employee'; // 一店普通员工，没有人事权限
const manager = 'sample_store'; // 一店店长，只能查看
const checker = 'independent_checker'; // 审批人，手上有一张待审批的入职单
const admin = 'operator'; // 系统管理员，只有这类账号能看组织和岗位
const names = ['本人资料', '本人待办', '组织', '岗位']; // 与下面四个查询依次对应
const queries = [
  ['me'],
  ['todo', 'list'],
  ['org', 'list'],
  ['position', 'list'],
];
const hidden = [identity, bank, pay, photo, remark]; // 任何人都不能从 AI 工具看到
const on = { PLAT_AGENT_ACCESS: '1' };

test.beforeAll(() => Terminal.build());

/** 打开总开关，准备一台电脑。 */
async function prepare(live: Live) {
  await live.backend.restart(on);
  const terminal = new Terminal();
  return terminal;
}

/** 打开网址，登录后核对短码已经填好。网址里的短码要马上去掉。 */
async function arrive(device: Device, page: Page, url: string) {
  await expect(page).toHaveURL(`${origin}/#/agent-login`, { timeout: 30_000 });
  const code = new URL(url).searchParams.get('code') ?? '';
  await expect(page.locator('#agent-code')).toHaveValue(code);
  // 第一次打开的网址带着短码，是命令行给的，其他地址都不能有。
  const first = device.addresses.indexOf(url);
  expect(first, '没有用命令行给的网址打开').toBeGreaterThanOrEqual(0);
  device.addresses.splice(first, 1);
}

/** 点「查看」，核对电脑，按需要选账套和范围。EVERY 是把能选的都选上。 */
async function check(page: Page, scopes: 'EVERY' | string[]) {
  await button(page, /^查\s?看$/).click();
  await expect(page.getByText('只允许你自己刚刚发起的登录')).toBeVisible();
  if (scopes.length === 0) return;
  // 只有一个账套时页面会自动选好。
  const book = page.locator('.ant-select');
  if (await book.locator('.ant-select-selection-placeholder').count()) {
    await book.click();
    await page.locator('.ant-select-item-option:visible').first().click();
  }
  // 灰掉的选不了，是这个账套里没有权限的项。
  if (scopes === 'EVERY') {
    for (const box of await page.getByRole('checkbox').all())
      if (await box.isEnabled()) await box.check();
    return;
  }
  for (const name of scopes) await page.getByRole('checkbox', { name }).check();
}

interface SignIn {
  person?: Person; // 填了就是在飞书里打开，不用输口令
  scopes: 'EVERY' | string[];
  size: Size;
  user: string;
}

/** 从发起到取回，走完一次登录。 */
async function signIn(live: Live, options: SignIn) {
  const terminal = await prepare(live);
  const { url } = await terminal.begin();
  const { person, size } = options;
  const device = await live.open({ client: Boolean(person), person, size });
  const page = await device.page();
  await page.goto(url);
  // 飞书里免登录，直接到核对页。
  if (!person) await submit(page, options.user);
  await arrive(device, page, url);
  await check(page, options.scopes);
  await shot(page, `${options.size}-${options.user}-核对电脑`);
  await button(page, /^允\s?许$/).click();
  await expect(page.getByText('请回到终端')).toBeVisible();
  const got = await terminal.collect();
  live.extra.push(...terminal.held);
  return { device, got, page, terminal };
}

/** 四项各查一次，返回结果。没有选的项目应当被拒绝。 */
async function readAll(terminal: Terminal, allowed: number) {
  const out: Reply[] = [];
  for (const [index, query] of queries.entries())
    out.push(await terminal.run(index < allowed ? 0 : 4, ...query));
  return out;
}

/** 本人在网页上看到的组织或岗位名称，地址与组织页、岗位页相同。 */
async function seen(device: Device, path: string) {
  const reply = await device.call(await device.token(), path);
  expect(reply.status).toBe(200);
  const names = reply.body.items.map((one: any) => (one.node ?? one).name);
  return names.toSorted();
}

/** 现在四项都用不了，令牌自己的情况也查不到。 */
async function dead(terminal: Terminal) {
  for (const query of [['status'], ...queries]) {
    const reply = await terminal.run(3, ...query);
    expect(reply.error?.code).toBe('UNAUTHENTICATED');
  }
}

/** MCP 说的和命令行一样，只有请求编号和时间不同。 */
async function same(terminal: Terminal, tool: string, reply?: Reply) {
  const asked = await terminal.ask(tool);
  expect(asked.isError).toBe(false);
  const told = JSON.parse(asked.content[0]?.text ?? '{}');
  expect(told.data).toEqual(reply?.data);
}

/** 每页两条，一直翻到最后一页。 */
async function turn(terminal: Terminal, kind: string) {
  const rows: unknown[] = [];
  for (let more = true, page = 1; more; page++) {
    const size = ['--page', `${page}`, '--page-size', '2'];
    const { data, meta } = await terminal.run(0, kind, 'list', ...size);
    rows.push(...data);
    more = Boolean(meta?.hasMore);
  }
  return rows;
}

/** 本人在网页上撤销，命令行马上用不了。 */
async function revoke(page: Page, terminal: Terminal, name: string) {
  await page.goto(`${origin}/#/app/ai-tools`);
  const row = page.locator('li[data-device]').first();
  await expect(row).toContainText('有效');
  await shot(page, name);
  await button(page, /^撤\s?销$/)
    .first()
    .click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /^撤\s?销$/ })
    .click();
  await expect(row).toContainText('已撤销');
  await dead(terminal);
}

both(
  '1 审批人：登录、本人资料和待办、MCP，网页撤销后马上失效',
  async (live, size) => {
    const options = { scopes: ['本人待办'], size, user: checker };
    const { got, page, terminal } = await signIn(live, options);
    // 没有组织和岗位的查看权限，选不了，查询也被拒绝。
    expect(got.data.canRead).toEqual(['本人资料', '本人待办']);
    const [me, todos, ...rest] = await readAll(terminal, 2);
    expect([me, todos].flatMap((one) => leaks(one, hidden))).toEqual([]);
    for (const one of rest) expect(one.error?.code).toBe('FORBIDDEN');
    await same(terminal, 'oshrm_me_get', me);
    await same(terminal, 'oshrm_todo_list', todos);
    // 待办给的网址能打开那张单据。
    const todo = (todos?.data ?? []).find((one: any) =>
      one.url?.includes('caseId='),
    );
    expect(Boolean(todo), '这个账号应当有人事待办').toBe(true);
    await page.goto(todo.url);
    await expect(page.getByRole('dialog')).toBeVisible({ timeout: 20_000 });
    await shot(page, `${size}-1-待办网址`, '[role=dialog]');
    await revoke(page, terminal, `${size}-1-AI工具页`);
  },
);

both('2 普通员工：只能选本人资料，别的都查不了', async (live, size) => {
  const options = { scopes: [], size, user: employee };
  const { got, terminal } = await signIn(live, options);
  expect(got.data.canRead).toEqual(['本人资料']);
  const [me, ...rest] = await readAll(terminal, 1);
  expect(me?.data.name).toBe('合成在职员');
  // 没有工号、联系方式和敏感内容，字段名也没有。
  expect(leaks(me, [...hidden, others], true)).toEqual([]);
  expect(Object.keys(me?.data.jobs[0]).toSorted()).toEqual([
    'company',
    'department',
    'hiredOn',
    'position',
    'relation',
    'status',
    'store',
    'supervisor',
  ]);
  for (const one of rest) expect(one.error?.code).toBe('FORBIDDEN');
});

both('3 店长：只看到自己门店', async (live, size) => {
  const options: SignIn = { scopes: 'EVERY', size, user: manager };
  const { got, terminal } = await signIn(live, options);
  const read = queries.filter((_, index) =>
    got.data.canRead.includes(names[index]),
  );
  expect(read.length).toBeGreaterThan(0);
  // 能读的都读一遍，没有二店的人，也没有敏感内容。
  for (const query of read) {
    const reply = await terminal.run(0, ...query);
    expect(leaks(reply, [...hidden, second])).toEqual([]);
    expect(JSON.stringify(reply)).not.toContain('二店');
  }
});

both('4 飞书里打开网址：免登录进来，短码还在', async (live, size) => {
  const person = live.member('示例甲');
  await live.link(person, employee);
  const options = { person, scopes: [], size, user: employee };
  const { got, terminal } = await signIn(live, options);
  expect(got.data.canRead).toEqual(['本人资料']);
  await terminal.run(0, 'me');
});

test('5 本人拒绝：取不到令牌，短码不能再用', async ({ live }) => {
  const terminal = await prepare(live);
  const { code, url } = await terminal.begin();
  const device = await live.open({ size: 'desktop' });
  const page = await device.page();
  await page.goto(url);
  await submit(page, employee);
  await arrive(device, page, url);
  await check(page, []);
  await button(page, /^拒\s?绝$/).click();
  await expect(page.getByText('这次登录不会成功')).toBeVisible();
  live.extra.push(...terminal.held);
  const refused = await terminal.collect(4);
  expect(refused.error?.code).toBe('FORBIDDEN');
  const again = await live.ask(
    'agent-logins/view',
    { userCode: code },
    await device.token(),
  );
  expect([again.status, again.body.reason]).toEqual([
    404,
    'AGENT_CODE_INVALID',
  ]);
  // 这个 404 是特意问的，不经过页面，不影响收尾检查。
  await terminal.run(3, 'me');
});

test('6 管理员填原因后撤销，记录写明是谁、为什么', async ({ live }) => {
  const options = { scopes: [], size: 'desktop' as Size, user: employee };
  const { terminal } = await signIn(live, options);
  await terminal.run(0, 'me');
  const { page } = await byPassword(live, 'desktop', admin);
  await editUser(page, employee);
  await expect(page.getByText('1 台有效')).toBeVisible();
  await page
    .locator('li[data-device]')
    .getByRole('button', { name: /^撤\s?销$/ })
    .click();
  const dialog = page.getByRole('dialog', { name: '撤销这台电脑的登录' });
  await dialog.locator('textarea').fill('电脑丢了');
  await dialog.getByRole('button', { name: /^撤\s?销$/ }).click();
  await expect(page.getByText('0 台有效')).toBeVisible();
  await dead(terminal);
  const records = await live.backend.rows(
    `SELECT concat_ws(' ', actor.username, event_code, details::jsonb ->> 'reason')
     FROM hcm_event AS event
     JOIN sys_users AS actor ON actor.id::text = split_part(event.actor_key, '/', 1)
     WHERE event_code LIKE 'AGENT%' ORDER BY event.id`,
  );
  expect(records).toEqual([
    `${employee} AGENT_TOKEN_ISSUE`,
    `${admin} AGENT_TOKEN_REVOKE_ADMIN 电脑丢了`,
  ]);
});

test('7 账号停用后马上失效，重新启用也不恢复', async ({ live }) => {
  const options = { scopes: [], size: 'desktop' as Size, user: employee };
  const { terminal } = await signIn(live, options);
  await terminal.run(0, 'me');
  await live.toggle(employee, 'DISABLE');
  await dead(terminal);
  await live.toggle(employee, 'ENABLE');
  await dead(terminal);
});

test('8 重启后端后照常能用，关掉总开关后不能查但能撤销', async ({ live }) => {
  const options = { scopes: [], size: 'desktop' as Size, user: employee };
  const { page, terminal } = await signIn(live, options);
  await live.backend.restart(on);
  await terminal.run(0, 'me');
  // 关掉以后，说法是暂时不能用，不是没有登录。
  await live.backend.restart();
  const closed = await terminal.run(9, 'me');
  expect(closed.error?.code).toBe('UNAVAILABLE');
  const { page: fresh } = await byPassword(live, 'desktop', employee);
  await page.close();
  await choose(fresh, 'AI 工具');
  await expect(fresh.getByText('AI 工具现在没有开启')).toBeVisible();
  await button(fresh, /^撤\s?销$/)
    .first()
    .click();
  await fresh
    .getByRole('dialog')
    .getByRole('button', { name: /^撤\s?销$/ })
    .click();
  await expect(fresh.locator('li[data-device]').first()).toContainText(
    '已撤销',
  );
  // 再打开也用不了。
  await live.backend.restart(on);
  await dead(terminal);
});

both('9 系统管理员：组织和岗位与网页一致，翻页不重不漏', async (live, size) => {
  const options: SignIn = { scopes: 'EVERY', size, user: admin };
  const { device, got, page, terminal } = await signIn(live, options);
  expect(got.data.canRead).toEqual(names);
  const [me, todos, orgs, positions] = await readAll(terminal, 4);
  expect(
    [me, todos, orgs, positions].flatMap((one) => leaks(one, hidden)),
  ).toEqual([]);
  // 和网页上看到的一样，不多也不少。
  const titles = (reply?: Reply) =>
    reply?.data.map((one: any) => one.name).toSorted();
  const tree = await seen(device, 'enterprise-org/visible-tree');
  const posts = await seen(device, 'positions?all=true');
  expect(tree.length).toBeGreaterThan(0);
  expect(posts.length).toBeGreaterThan(0);
  expect(titles(orgs)).toEqual(tree);
  expect(titles(positions)).toEqual(posts);
  // 分页取完和一次取完相同。
  expect(await turn(terminal, 'org')).toEqual(orgs?.data);
  expect(await turn(terminal, 'position')).toEqual(positions?.data);
  await same(terminal, 'oshrm_org_list', orgs);
  await same(terminal, 'oshrm_position_list', positions);
  await revoke(page, terminal, `${size}-9-AI工具页`);
});
