// 飞书登录全流程联调：真实后端、真实页面、真实 PostgreSQL，只有飞书是本机模拟的。
// 用 e2e/feishu-live/run.sh 准备环境和运行。通过不代表真实飞书可用，那要另外核实。
// 每条用例结束时都查一遍：凭据没有留在日志、数据库、浏览器里，没有外部请求。
// 用例前的编号指飞书登录验收清单里的条目。
import type { Page } from '@playwright/test';

import type { Device, Size } from './feishu-live/device';
import type { Live } from './feishu-live/live';

import { expect } from '@playwright/test';

import { origin } from './feishu-live/backend';
import {
  both,
  button,
  byFeishu,
  byPassword,
  choose,
  editUser,
  entered,
  entry,
  leave,
  login,
  me,
  shot,
  submit,
  told,
  wrong,
} from './feishu-live/live';
// 范围核对与预览用例共用同一套敏感标记。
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

// 虚构账号，口令相同，准备环境时随机生成。
const employee = 'sample_employee'; // 一店普通员工，没有人事权限
const manager = 'sample_store'; // 一店店长，只能查看
const officer = 'unified_member'; // 经办 HR
const admin = 'operator'; // 系统管理员
const profile = `${origin}/#/app/my-profile`;
const binding = '当前飞书身份'; // 绑定页上的文字

/** 让服务器收回一台设备现在的登录，页面并不知道。 */
async function revoke(live: Live, device: Device) {
  const reply = await live.ask('logout', {}, await device.token());
  expect(reply.status).toBe(200);
}

/** 一台设备用过的令牌现在是否还有效。 */
async function valid(device: Device, token: string) {
  const reply = await device.call(token, 'me');
  expect([200, 401]).toContain(reply.status);
  return reply.status === 200;
}

/** 刷新后仍在系统里。 */
async function kept(page: Page) {
  await page.reload();
  await entered(page);
}

/** 刚刚绑定的时间，按上海时间写，允许跨过一分钟。 */
function justNow() {
  const zone = { hour12: false, timeZone: 'Asia/Shanghai' };
  const minutes = [0, 1, 2].map((ago) =>
    new Date(Date.now() - ago * 60_000)
      .toLocaleString('sv-SE', zone)
      .slice(0, 16),
  );
  return new RegExp(`绑定时间 (?:${minutes.join('|')})`);
}

/** 解绑弹窗，管理员和本人用的标题相同。 */
function unbinding(page: Page) {
  const dialog = page.getByRole('dialog', { name: '解除飞书绑定' });
  const confirm = dialog.getByRole('button', { name: /解除绑定/ });
  return { confirm, dialog };
}

/** 解绑后可以换另一个飞书号。 */
async function bindOther(live: Live, device: Device, page: Page) {
  device.person = live.member('示例乙');
  await button(page, '用飞书登录').click();
  await expect(page.getByText(`${binding}：示例乙`)).toBeVisible();
  await submit(page, employee);
  await entered(page);
  expect(await me(device)).toBe(employee);
}

/** 本人在头像菜单里解绑。先输错一次，check 在这时核对登录没有受影响。 */
async function unbindSelf(live: Live, page: Page, check: () => Promise<void>) {
  await choose(page, '解除飞书绑定');
  const { confirm, dialog } = unbinding(page);
  const field = dialog.locator('input[type=password]');
  await field.fill(wrong(live));
  await confirm.click();
  await expect(dialog.getByRole('alert')).toContainText('口令不对');
  await check();
  await live.fill(field);
  await confirm.click();
}

// 每次请求都不同的内容：追踪号、名册行号、快照号和核对时间，与权限无关。
const volatile = new Set(['evaluatedAt', 'key', 'snapshot', 'traceId']);

// 决定一个人能看到什么的接口：身份、权限码、菜单、本人资料、业务范围、名册和账号。
const surfaces: [string, object?][] = [
  ['me'],
  ['perm-codes'],
  ['routes'],
  ['hcm/my-profile'],
  ['hcm/my-scopes'],
  ['enterprise-personnel/capabilities'],
  ['enterprise-personnel-daily/list', { page: 1, size: 50, tab: 'ALL' }],
  ['users?page=1&pageSize=50'],
];

/** 一个令牌能看到的全部范围，去掉每次都不同的内容。 */
async function scope({ device }: { device: Device }) {
  const token = await device.token();
  // 逐个接口取回状态码和正文。
  const replies = surfaces.map(async ([path, body]) => [
    path,
    await device.call(token, path, body),
  ]);
  const text = JSON.stringify(
    Object.fromEntries(await Promise.all(replies)),
    (key, value) =>
      volatile.has(key) && typeof value === 'string' ? '' : value,
  );
  return JSON.parse(text);
}

/** 按返回键不会带着旧登录码再登录一次。页面会重新加载，要等它停下。 */
async function backOnce(device: Device, page: Page) {
  const before = await device.exchanges('feishu/login');
  await page.goBack();
  await page.waitForTimeout(1500);
  await entered(page);
  const after = await device.exchanges('feishu/login');
  expect(after).toHaveLength(before.length);
}

/** 待入职的人在绑定页里激活账号，设好口令后回到绑定页。 */
async function activated(live: Live, page: Page, size: Size) {
  const user = await live.newcomer();
  await button(page, '首次激活').click();
  const dialog = page.getByRole('dialog', { name: '首次激活' });
  await live.activate(dialog, user);
  await shot(page, `${size}-1d-绑定页里激活`, '[role=dialog]');
  await dialog.getByRole('button', { name: '首次激活' }).click();
  await expect(dialog).toBeHidden();
  return user.name;
}

/** 待入职账号只能用自己的入职单：名册按没有登录处理，「我的资料」按没有权限处理。 */
async function entryOnly(device: Device) {
  const all = await device.exchanges();
  // 先证明这个令牌有效，否则下面的拒绝说明不了问题。
  const own = all.filter(({ path }) => path.startsWith('my-entry'));
  expect(own.length).toBeGreaterThan(0);
  expect(new Set(own.map(({ status }) => status))).toEqual(new Set([200]));
  const token = await device.token();
  const list = { page: 1, size: 20, tab: 'ALL' };
  const roster = await device.call(
    token,
    'enterprise-personnel-daily/list',
    list,
  );
  const mine = await device.call(token, 'hcm/my-profile');
  expect([roster.status, mine.status]).toEqual([401, 403]);
}

/** 从工作台再点一次：同一个人沿用原来的登录，原标签页不重新加载。 */
async function reopened(device: Device, page: Page) {
  await page.evaluate(() => Object.assign(window, { kept: true }));
  const again = await device.page();
  await again.goto(entry);
  await entered(again);
  await page.bringToFront();
  expect(await page.evaluate(() => Reflect.get(window, 'kept'))).toBe(true);
}

/** 没有用户管理权限的人，直接调用管理员的解绑接口也被拒绝。 */
async function cannotUnbind(device: Device) {
  const input = { linkId: 1, reason: '试探', userId: 1 };
  for (const path of ['read', 'unbind']) {
    const url = `enterprise-users/feishu/${path}`;
    const { body, status } = await device.call(
      await device.token(),
      url,
      input,
    );
    expect([status, body.reason]).toEqual([403, 'ACCOUNT_FORBIDDEN']);
  }
}

/** 管理员在用户管理里解绑。用电脑办理，手机宽度点不到「编辑」，见任务卡。 */
async function unbindByAdmin(live: Live, size: Size) {
  const { page } = await byPassword(live, 'desktop', admin);
  await editUser(page, '合成在职员');
  await expect(page.getByText('已绑定飞书')).toBeVisible();
  await expect(page.getByText(justNow())).toBeVisible();
  await shot(page, `${size}-5a-用户管理`, '.ant-drawer-content');
  await button(page, /解除绑定/).click();
  const { confirm, dialog } = unbinding(page);
  await dialog.locator('textarea').fill('本人换了飞书账号');
  await confirm.click();
  await expect(page.getByText('没有绑定飞书')).toBeVisible();
}

// 验收 B01、B03、B06。
both('1 浏览器：首次绑定进首页，退出后再登录直接进入', async (live, size) => {
  const device = await live.open({ person: live.member('示例甲'), size });
  const page = await device.page();
  await page.goto(login);
  await expect(button(page, '用飞书登录')).toBeVisible();
  await shot(page, `${size}-1a-登录页`);
  await button(page, '用飞书登录').click();
  await expect(page.getByText(`${binding}：示例甲`)).toBeVisible();
  await shot(page, `${size}-1b-绑定页`);
  await submit(page, employee);
  await entered(page);
  await shot(page, `${size}-1c-绑定后进首页`);
  expect(await live.records()).toEqual(['FEISHU_BIND COMPLETED']);
  await leave(page);
  // 第二次不再要求绑定。普通浏览器从头到尾没有加载飞书脚本。
  await button(page, '用飞书登录').click();
  await entered(page);
  expect(await device.exchanges('feishu/bind')).toHaveLength(1);
  expect([await me(device), device.scripts]).toEqual([employee, 0]);
  await backOnce(device, page);
});

// 验收 B07。
both('1 浏览器：登录前想打开的页面，登录后回到那里', async (live, size) => {
  const person = live.member('示例甲');
  await live.link(person, manager);
  const device = await live.open({ person, size });
  const page = await device.page();
  await page.goto(`${origin}/#/app/personnel`);
  await button(page, '用飞书登录').click();
  await expect(page).toHaveURL(`${origin}/#/app/personnel`);
  await entered(page);
});

// 验收 B08、E24。
both(
  '1 待入职的人：在绑定页先激活，再绑定，只进自己的入职单',
  async (live, size) => {
    const person = live.member('示例甲');
    const device = await live.open({ client: true, person, size });
    const page = await device.page();
    await page.goto(entry);
    await submit(page, await activated(live, page, size));
    await entered(page);
    await shot(page, `${size}-1e-待入职进入`);
    await entryOnly(device);
    // 再从工作台打开，同样直接进入自己的入职单。
    const home = page.url();
    await revoke(live, device);
    await page.goto(entry);
    await entered(page);
    expect(page.url()).toBe(home);
  },
);

// 验收 A01 至 A04。
both('2 飞书里：首次绑定，口令先错一次，再打开沿用登录', async (live, size) => {
  const person = live.member('示例甲');
  const device = await live.open({ client: true, person, size });
  const page = await device.page();
  await page.goto(entry);
  await expect(page.getByText(`${binding}：示例甲`)).toBeVisible();
  await submit(page, employee, wrong(live));
  await told(page, '还可以再试 4 次');
  await expect(page.locator('input[type=password]')).toHaveValue('');
  await shot(page, `${size}-2a-口令不对`);
  await submit(page, employee);
  await entered(page);
  await reopened(device, page);
  // 第二次由服务器答复沿用，没有换新令牌。
  const logins = await device.exchanges('feishu/login');
  const outcomes = logins.map(({ body }) => body.outcome);
  expect(outcomes).toEqual(['BIND_REQUIRED', 'KEPT']);
});

// 验收 A09，服务器收回登录的情况。
both('2 飞书里：登录失效后自动试一次，再失效就停下', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const logins = () => device.exchanges('feishu/login');
  const count = async () => logins().then(({ length }) => length);
  // 服务器收回登录，页面自动重新登录，并回到原来的页面。
  await revoke(live, device);
  await page.reload();
  await expect.poll(count).toBe(2);
  await entered(page);
  await expect(page).toHaveURL(profile);
  // 刚自动登录过又失效，停在登录页由本人决定。
  await revoke(live, device);
  await page.reload();
  await expect(button(page, '用飞书登录')).toBeVisible();
  await page.waitForTimeout(1500);
  expect(await count()).toBe(2);
  await button(page, '用飞书登录').click();
  await entered(page);
  expect(await me(device)).toBe(employee);
});

// 验收 A08。
both('2 飞书里：本人退出后停在登录页，刷新也不自动登录', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const before = await device.token();
  await leave(page);
  await page.reload();
  await expect(button(page, '用飞书登录')).toBeVisible();
  await page.waitForTimeout(1500);
  await expect(page).toHaveURL(/#\/auth\/login/);
  expect(await device.exchanges('feishu/login')).toHaveLength(1);
  expect(await valid(device, before)).toBe(false);
});

// 验收 A05，乙已经绑定。
both('3 换人：乙从飞书打开只进乙的账号，甲的旧令牌失效', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page: old } = await byFeishu(live, options);
  const before = await device.token();
  expect(await valid(device, before)).toBe(true);
  // 同一台设备换成乙。
  device.person = live.member('示例乙');
  await live.link(device.person, manager);
  const page = await device.page();
  await page.goto(entry);
  await entered(page);
  expect(await me(device)).toBe(manager);
  expect(await valid(device, before)).toBe(false);
  // 甲留下的标签页也换成乙，不再显示甲的内容。
  await old.bringToFront();
  await expect(old.getByText('合成在职员')).toHaveCount(0);
  await entered(old);
  await shot(page, `${size}-3-换成乙`, '[role=banner]');
});

// 乙放弃绑定时，也不能留下甲的登录。
both('3 换人：乙没有绑定时，离开绑定页后甲也退出', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const before = await device.token();
  device.person = live.member('示例乙');
  await page.goto(entry);
  await expect(page.getByText(`${binding}：示例乙`)).toBeVisible();
  await button(page, '用账号口令登录').click();
  await expect(page).toHaveURL(login);
  expect(await valid(device, before)).toBe(false);
});

// 乙第一次在这台设备上绑定。
both('3 换人：乙绑定成功后，甲的旧令牌失效', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const before = await device.token();
  device.person = live.member('示例乙');
  await page.goto(entry);
  await submit(page, manager);
  await entered(page);
  expect(await me(device)).toBe(manager);
  expect(await valid(device, before)).toBe(false);
});

// 验收 C11、E25。
both('4 普通员工从飞书进来只看到自己的资料', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  await expect(page).toHaveURL(profile);
  await expect(page.getByText('合成在职员').first()).toBeVisible();
  // 直接改网址也进不了花名册。
  await page.goto(`${origin}/#/app/personnel`);
  await page.waitForLoadState('networkidle');
  const marks = [others, identity, bank, pay, photo, remark];
  const text = await page.locator('body').innerText();
  expect(leaks(text, marks)).toEqual([]);
  // 页面收到的全部接口内容也逐项核对。
  const all = await device.exchanges();
  const business = all.filter(({ path }) => /^(?:enter|hcm)/.test(path));
  const found = business.flatMap(({ body }) => leaks(body, marks));
  expect(business.length).toBeGreaterThan(0);
  expect(found).toEqual([]);
  await cannotUnbind(device);
});

// 验收 A07、E21。四种身份各比一遍。
for (const user of [employee, manager, officer, admin])
  both(`4 ${user} 用飞书和用口令看到的范围相同`, async (live, size) => {
    const client = true;
    const feishu = await byFeishu(live, { client, size, user });
    await shot(feishu.page, `${size}-4-${user}`, '[role=banner]');
    const plain = await byPassword(live, size, user);
    // 菜单、权限、名单逐项相同，页面落在同一处。
    expect(feishu.page.url()).toBe(plain.page.url());
    const seen = await scope(feishu);
    expect(seen).toEqual(await scope(plain));
    const staff = seen['enterprise-personnel-daily/list'];
    const open = [manager, officer].includes(user);
    expect(staff.status).toBe(open ? 200 : 403);
    // 店长只看到本店的人，看不到工资和证件。
    if (user === manager)
      expect(leaks(staff.body, [second, identity, bank, pay])).toEqual([]);
  });

// 验收 E22、E23、E27。
both('5 管理员解绑：飞书登录马上失效，口令登录不受影响', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const plain = await byPassword(live, size, employee);
  await unbindByAdmin(live, size);
  // 飞书登录的令牌马上不能用，页面下一次请求后要求重新绑定。
  expect(await valid(device, await device.token())).toBe(false);
  await page.reload();
  await expect(page.getByText(`${binding}：示例甲`)).toBeVisible();
  await kept(plain.page);
  // 业务记录写明谁、对哪个账号、做了什么、为什么。
  const trail = await live.trail();
  expect(trail).toEqual([
    `${employee} ${employee} FEISHU_BIND`,
    `${admin} ${employee} FEISHU_UNBIND_ADMIN 本人换了飞书账号`,
  ]);
  // 本人可以用同一个飞书重新绑定。
  await submit(page, employee);
  await entered(page);
  expect(await me(device)).toBe(employee);
});

// 验收 B09、E23、E27。
both('5 本人解绑：飞书登录马上失效，口令登录不受影响', async (live, size) => {
  const options = { client: false, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const plain = await byPassword(live, size, employee);
  const held = await device.token();
  await unbindSelf(live, page, async () => {
    await shot(page, `${size}-5b-本人解绑口令不对`, '[role=dialog]');
    expect(await valid(device, held)).toBe(true);
  });
  await expect(page).toHaveURL(login);
  expect(await valid(device, held)).toBe(false);
  await kept(plain.page);
  // 业务记录写明是本人解绑。
  const trail = await live.trail();
  expect(trail.at(-1)).toBe(`${employee} ${employee} FEISHU_UNBIND_SELF`);
  await bindOther(live, device, page);
});
