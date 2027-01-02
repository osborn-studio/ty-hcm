// 改密码和当面重置全流程联调：真实后端、真实页面、真实 PostgreSQL，只有飞书是模拟的。
// 用 e2e/feishu-live/run.sh 准备环境和运行。每条结束时照样查凭据有没有留在日志、数据库和浏览器里。
import type { Page } from '@playwright/test';

import type { Device, Size } from './feishu-live/device';
import type { Live } from './feishu-live/live';

import { randomUUID } from 'node:crypto';

import { expect } from '@playwright/test';

import { origin } from './feishu-live/backend';
import {
  both,
  button,
  byFeishu,
  byPassword,
  editUser,
  entered,
  entry,
  login,
  me,
  shot,
  submit,
  told,
  wrong,
} from './feishu-live/live';

const employee = 'sample_employee'; // 虚构的普通员工
const admin = 'operator'; // 虚构的系统管理员
const second = 'sample_admin'; // 另一位虚构的系统管理员

/** 随机生成一个合格的新密码，收尾时查它没有留下。 */
function fresh(live: Live) {
  const value = `new-${randomUUID()}`;
  live.extra.push({ label: '新密码', value });
  return value;
}

/** 从头像菜单打开修改密码页。 */
async function openChange(page: Page) {
  await page.locator('.shell-me button').first().click();
  await page.getByRole('menuitem', { name: '修改密码' }).click();
  await expect(page).toHaveURL(`${origin}/#/app/password`);
  await expect(page.getByRole('heading', { name: '修改密码' })).toBeVisible();
}

/** 填两次新密码。 */
async function repeat(page: Page, password: string) {
  await page.getByLabel('新密码', { exact: true }).fill(password);
  await page.getByLabel('再输入一次新密码').fill(password);
}

/** 服务器已经不认这台设备的令牌。 */
async function ended(device: Device, token: string) {
  const reply = await device.call(token, 'me');
  expect(reply.status).toBe(401);
}

both('改密码：输错旧密码不退出，改好后各处都要重新登录', async (live, size) => {
  const other = await byPassword(live, 'desktop', employee);
  const { device, page } = await byFeishu(live, {
    client: true,
    size,
    user: employee,
  });
  const held = [await device.token(), await other.device.token()] as const;
  await openChange(page);
  await shot(page, `${size}-1a-修改密码`);
  const next = fresh(live);
  // 输错旧密码只清空旧密码，仍在本页。
  await page.getByLabel('旧密码').fill(wrong(live));
  await repeat(page, next);
  await button(page, '修改密码').click();
  await told(page, '旧密码不对');
  await shot(page, `${size}-1b-旧密码不对`);
  await live.fill(page.getByLabel('旧密码'));
  await button(page, '修改密码').click();
  // 绑定还在，飞书里会自动重新登录，换成新的令牌。原来的令牌都作废。
  await expect(page).not.toHaveURL(/#\/(?:app\/password|auth)/, {
    timeout: 30_000,
  });
  await entered(page);
  await ended(device, held[0]);
  await ended(other.device, held[1]);
  expect(await device.token()).not.toBe(held[0]);
  expect(await me(device)).toBe(employee);
  // 另一台电脑刷新后回登录页，旧密码登不进，新密码可以。
  await other.page.reload();
  await expect(other.page).toHaveURL(/#\/auth\/login/);
  await submit(other.page, employee);
  await expect(other.page).toHaveURL(/#\/auth\/login/);
  await submit(other.page, employee, next);
  await entered(other.page);
});

/** 管理员在用户编辑页发凭据，返回页面上显示的凭据。 */
async function issued(live: Live, size: Size) {
  const { device, page } = await byPassword(live, 'desktop', admin);
  await editUser(page, '合成在职员');
  await button(page, '重置密码').click();
  const dialog = page.getByRole('dialog', { name: '重置密码' });
  await expect(dialog).toContainText('请先当面核对是本人');
  await shot(page, `${size}-2a-发凭据前`, '[role=dialog]');
  await dialog.getByRole('button', { name: '已当面核对，发凭据' }).click();
  await expect(dialog).toContainText('凭据只显示这一次');
  await shot(page, `${size}-2b-凭据`, '[role=dialog]');
  const text = (await dialog.textContent()) ?? '';
  const shown = text.match(/(?:[A-Z2-7]{4}-){6}[A-Z2-7]{2}/)?.[0] ?? '';
  // 两种写法都不能留在日志和数据库里。
  live.extra.push(
    { label: '重置凭据', value: shown },
    { label: '重置凭据', value: shown.replaceAll('-', '') },
  );
  expect(shown).not.toBe('');
  expect(
    await device.exchanges('enterprise-users/password-reset/issue'),
  ).toHaveLength(1);
  // 关掉以后再打开，看不到刚才的凭据。
  await dialog.getByRole('button', { name: /关\s?闭/ }).click();
  await button(page, '重置密码').click();
  await expect(dialog).not.toContainText(shown);
  await page.close();
  return shown;
}

/** 本人在登录页用凭据设新密码。 */
async function redeem(page: Page, credential: string, password: string) {
  await button(page, '我有重置凭据').click();
  const dialog = page.getByRole('dialog', { name: '用凭据设置新密码' });
  await dialog.getByLabel('登录名').fill(employee);
  await dialog.getByLabel('重置凭据').fill(credential);
  await dialog.getByLabel('新密码', { exact: true }).fill(password);
  await dialog.getByLabel('再输入一次新密码').fill(password);
  return dialog;
}

both(
  '忘记密码：管理员当面发凭据，本人设好后网页和飞书都能进',
  async (live, size) => {
    const { device, page } = await byFeishu(live, {
      client: true,
      size,
      user: employee,
    });
    const held = await device.token();
    const credential = await issued(live, size);
    // 发出凭据时旧登录就停了，飞书里也暂时进不来。
    await ended(device, held);
    await page.goto('about:blank');
    await page.goto(entry);
    // 设备上留着的旧登录已经失效，直接到登录页说明原因和下一步。
    await told(page, '这个账号现在不能使用');
    await expect(page).toHaveURL(login);
    await expect(
      page.getByText('忘记密码，请找系统管理员当面重置。'),
    ).toBeVisible();
    await shot(page, `${size}-2c-登录页说明`);
    const next = fresh(live);
    const dialog = await redeem(page, credential, next);
    await shot(page, `${size}-2d-设新密码`, '[role=dialog]');
    await dialog.getByRole('button', { name: '设置新密码' }).click();
    await expect(dialog).toBeHidden();
    // 用过的凭据不能再用。
    const replay = await redeem(page, credential, fresh(live));
    await replay.getByRole('button', { name: '设置新密码' }).click();
    await expect(replay.getByRole('alert')).toContainText('登录名或凭据不对');
    await replay.getByRole('button', { name: /取\s?消/ }).click();
    await expect(replay).toBeHidden();
    await submit(page, employee, next);
    await entered(page);
    // 绑定还在，换一个标签页从飞书打开也能进。
    const again = await device.page();
    await again.goto(entry);
    await entered(again);
    expect(await me(device)).toBe(employee);
  },
);

both('对方也是系统管理员：不给重置，写明原因', async (live, size) => {
  const other = await byPassword(live, 'desktop', second);
  const { device, page } = await byPassword(live, size, admin);
  await editUser(page, '合成管理员乙');
  await expect(
    page.getByText('对方也是系统管理员，不能由一个人重置。请对方用飞书登录。'),
  ).toBeVisible();
  await expect(button(page, '重置密码')).toHaveCount(0);
  await shot(page, `${size}-4a-对方也是系统管理员`);
  // 绕过页面直接发也被拒绝，对方照常使用，密码也没有变。
  const { body } = await other.device.call(await other.device.token(), 'me');
  const reply = await device.call(
    await device.token(),
    'enterprise-users/password-reset/issue',
    { userId: body.id },
  );
  expect([reply.status, reply.body.reason]).toEqual([
    409,
    'PASSWORD_RESET_ADMIN',
  ]);
  expect(await me(other.device)).toBe(second);
  await byPassword(live, 'desktop', second);
});

both('待入职的人：改密码后仍只看到自己的入职单', async (live, size) => {
  const user = await live.newcomer();
  const device = await live.open({ size });
  const page = await device.page();
  await page.goto(login);
  await button(page, '首次激活').click();
  const dialog = page.getByRole('dialog', { name: '首次激活' });
  await live.activate(dialog, user);
  await dialog.getByRole('button', { name: '首次激活' }).click();
  await expect(dialog).toBeHidden();
  await submit(page, user.name);
  await expect(page).toHaveURL(`${origin}/#/app/my-entry`);
  await entered(page);
  await openChange(page);
  const next = fresh(live);
  await live.fill(page.getByLabel('旧密码'));
  await repeat(page, next);
  await button(page, '修改密码').click();
  await expect(page).toHaveURL(/#\/auth\/login/);
  await submit(page, user.name, next);
  await expect(page).toHaveURL(`${origin}/#/app/my-entry`);
  await entered(page);
  // 入职单照常读得到。
  const all = await device.exchanges();
  const mine = all.filter(({ path }) => path.startsWith('my-entry'));
  expect(mine.at(-1)?.status).toBe(200);
  await shot(page, `${size}-3a-改密码后的入职单`);
});
