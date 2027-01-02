// 联调用例的共用部分：每条用例一套独立的库、后端和模拟飞书，结束时统一查泄露。
import type { Browser, Locator, Page } from '@playwright/test';

import type { Phone, Size } from './device';
import type { Person } from './feishu';
import type { Scene, Secret } from './sweep';

import { createCipheriv, randomUUID } from 'node:crypto';
import { join } from 'node:path';
import process from 'node:process';

import { test as base, expect } from '@playwright/test';

import { localChrome } from '../org01-isolation';
import { Backend, feishuPort, origin, proveFence, secret } from './backend';
import { answered, Device, fits, sizes } from './device';
import { Feishu, person } from './feishu';
import { sweep } from './sweep';

/** 与页面相同的口令传输加密。 */
function sealed(password: string) {
  const key = secret('transport');
  const cipher = createCipheriv(`aes-${key.length * 8}-cbc`, key, key);
  return cipher.update(password, 'utf8', 'base64') + cipher.final('base64');
}

// 还没有激活的待入职账号。
interface Newcomer {
  issueNo: string; // 激活单号
  name: string; // 登录名
  token: string; // 一次性激活凭据
}

/** 一条用例的全部参与方。 */
export class Live implements Scene {
  private browser: Browser;
  backend = new Backend();
  devices: Device[] = [];
  extra: Secret[] = []; // 不经过页面时用到的凭据
  feishu = new Feishu(secret('feishu-secret'));
  people: Person[] = [];

  constructor(browser: Browser) {
    this.browser = browser;
  }

  /** 填写激活表单。凭据只显示一次，不能留下。 */
  async activate(dialog: Locator, user: Newcomer) {
    await dialog.getByLabel('激活单号').fill(user.issueNo);
    await dialog.getByLabel('一次性激活凭据').fill(user.token);
    await this.fill(dialog.getByLabel('设置密码'));
    await this.fill(dialog.getByLabel('再次输入密码'));
  }

  /** 不带登录直接请求后端，返回状态码和正文。 */
  async ask(path: string, data: object, token = '') {
    const response = await fetch(`${origin}/admin/v1/${path}`, {
      body: JSON.stringify(data),
      headers: {
        'Content-Type': 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      method: 'POST',
    });
    const body = (await response.json()) as Record<string, any>;
    return { body, status: response.status };
  }

  /** 用正确的口令和指定的凭据绑定。 */
  bind(ticket: string, user: string) {
    const password = sealed(secret('password'));
    this.extra.push(
      { label: '口令密文', value: password },
      { label: '绑定凭据', value: ticket },
    );
    return this.ask('feishu/bind', { password, ticket, username: user });
  }

  /** 收尾：先查泄露，再停后端和模拟飞书，删掉本条用例的库。 */
  async close(passed: boolean) {
    try {
      if (passed) await sweep(this);
    } finally {
      await Promise.all(this.devices.map(({ context }) => context.close()));
      await this.backend.stop();
      await this.feishu.stop();
      await this.backend.discard();
    }
  }

  /** 填入正确的口令，报错时不带出内容。 */
  async fill(field: Locator) {
    await field.fill(secret('password')).catch(() => {
      throw new Error('口令框不可用');
    });
  }

  /** 让一个账号先绑好，用于绑定之后的场景。直接调接口，与页面的步骤相同。 */
  async link(member: Person, user: string) {
    const begun = await this.ask('feishu/begin', { mode: 'CLIENT' });
    const { state } = begun.body;
    const code = this.feishu.issue(member);
    const opened = await this.ask('feishu/login', { code, state });
    const bound = await this.bind(opened.body.bindPage?.ticket, user);
    expect(bound.body.outcome, '预先绑定没有成功').toBe('SIGNED_IN');
    for (const value of [state, bound.body.tokens.access_token])
      this.extra.push({ label: '预先绑定的凭据', value });
  }

  /** 飞书里的一名成员。 */
  member(name: string, tenant?: string) {
    const found = person(name, tenant);
    this.people.push(found);
    return found;
  }

  /** 由管理员给待入职的人发一份激活凭据。 */
  async newcomer(): Promise<Newcomer> {
    const password = sealed(secret('password'));
    const grant = { grant_type: 'password', password, username: 'operator' };
    const office = await this.ask('login', grant);
    const name = secret('newcomer');
    const [id] = await this.backend.rows(
      `SELECT id FROM sys_users WHERE username = '${name}'`,
    );
    const path = 'enterprise-personnel-activation/issue';
    const input = { requestId: randomUUID(), userId: Number(id) };
    const reply = await this.ask(path, input, office.body.access_token);
    expect(reply.status, '没有发出激活凭据').toBe(200);
    // 凭据只在这份应答里出现一次，收尾时要查它没有留下。
    const { issueNo, token } = reply.body;
    this.extra.push({ label: '激活凭据', value: token });
    return { issueNo, name, token };
  }

  /** 开一台新设备。 */
  async open(options: {
    client?: boolean;
    person?: Person;
    phone?: Phone;
    size: Size;
  }) {
    const device = await Device.open(this.browser, this.feishu, options);
    this.devices.push(device);
    return device;
  }

  /** 飞书登录的业务记录，格式为动作、结果和原因。 */
  records() {
    return this.backend.rows(
      `SELECT concat_ws(' ', event_code, outcome, nullif(reason_code, ''))
       FROM hcm_event WHERE event_code LIKE 'FEISHU%' ORDER BY id`,
    );
  }

  /** 准备好库、模拟飞书和后端。 */
  async start() {
    await this.feishu.start(feishuPort);
    await this.backend.prepare();
    await this.backend.start();
  }

  /** 管理员在用户管理里停用或启用一个人，预检后确认。 */
  async toggle(name: string, action: 'DISABLE' | 'ENABLE') {
    const { page } = await byPassword(this, 'desktop', 'operator');
    await editUser(page, name);
    await page.locator(`[data-identity="${action}"]`).click();
    await page.getByTestId('user-reason').fill('联调用的虚构账号');
    await page.getByTestId('save').first().click();
    await page.getByTestId('user-confirm').first().click();
    await expect(page.getByTestId('user-confirm')).toHaveCount(0);
    await page.close();
  }

  /** 刚才是谁对哪个账号做了什么，写了什么原因。不在五分钟内的不算。 */
  trail() {
    return this.backend.rows(
      `SELECT concat_ws(' ', coalesce(actor.username, '访客'), target.username,
         event_code, details::jsonb ->> 'reason')
       FROM hcm_event AS event
       LEFT JOIN sys_users AS actor
         ON actor.id::text = split_part(event.actor_key, '/', 1)
       LEFT JOIN sys_users AS target ON 'feishu:' || target.id = event.object_key
       WHERE event_code LIKE 'FEISHU%'
         AND event.created_at > now() - interval '5 minutes'
       ORDER BY event.id`,
    );
  }
}

/**
 * 每条用例自带一套独立环境。浏览器只能访问本机，不留回放和录像。
 * 设置写在这里，几组一起跑时每组都算数。另外调用 test.use 只对第一组有效。
 */
export const test = base.extend<{ live: Live }, { fence: boolean }>({
  channel: 'chrome',
  // 每个进程先证明后端出不了本机。
  fence: [
    async ({ browserName }, use) => {
      await proveFence();
      await use(Boolean(browserName));
    },
    { auto: true, scope: 'worker' },
  ],
  launchOptions: localChrome,
  live: async ({ browser }, use, info) => {
    info.setTimeout(120_000); // 要建库和启动后端，默认的时间不够
    // 用例失败时不再查泄露，免得盖住真正的原因。
    const live = new Live(browser);
    try {
      await live.start();
      await use(live);
    } finally {
      await live.close(info.status === info.expectedStatus);
    }
  },
  trace: 'off',
  video: 'off',
});

/** 同一条用例在电脑宽度和手机宽度各跑一遍。 */
export function both(
  title: string,
  body: (live: Live, size: Size) => Promise<void>,
) {
  for (const size of Object.keys(sizes) as Size[])
    test(`${size} ${title}`, ({ live }) => body(live, size));
}

export const entry = `${origin}/feishu/entry`; // 飞书工作台里的入口
export const login = `${origin}/#/auth/login`;
export const button = (page: Page, name: RegExp | string) =>
  page.getByRole('button', { name });

/** 在登录页或绑定页填写并提交。报错时不带出口令。 */
export async function submit(page: Page, user: string, password?: string) {
  await page.locator('input').first().fill(user);
  // 关掉的激活弹窗还留着看不见的口令框。
  const field = page.locator('input[type=password]:visible');
  await field.fill(password ?? secret('password')).catch(() => {
    throw new Error('登录控件不可用');
  });
  await field.press('Enter');
}

/** 每次不同的错误口令，同样不能留下。 */
export function wrong(live: Live) {
  const value = `wrong-${randomUUID()}`;
  live.extra.push({ label: '错误口令', value });
  return value;
}

/** 设备现在登录的是谁，以服务器的回答为准。 */
export async function me(device: Device) {
  const reply = await device.call(await device.token(), 'me');
  return reply.body.username;
}

/** 已经进入系统，并且各接口都有了结果。 */
export async function entered(page: Page) {
  await page.waitForURL(/#\/app\//, { timeout: 30_000 });
  await page.waitForLoadState('networkidle');
  // 上面那句每打开一次网页只算一次，登录后是站内换页，接口要另外等。
  await answered(page);
}

/** 从头像菜单选一项。 */
export async function choose(page: Page, name: string) {
  await page.getByRole('button', { name: /^本人菜单 / }).click();
  await page.getByRole('menuitem', { name }).click();
}

/** 一台已经用口令登录的设备。 */
export async function byPassword(live: Live, size: Size, user: string) {
  const device = await live.open({ size });
  const page = await device.page();
  await page.goto(login);
  await submit(page, user);
  await entered(page);
  return { device, page };
}

/** 一台已经从飞书进入的设备，账号事先绑好。 */
export async function byFeishu(
  live: Live,
  options: { client: boolean; phone?: Phone; size: Size; user: string },
) {
  const { client, phone, size, user } = options;
  const person = live.member('示例甲');
  await live.link(person, user);
  const device = await live.open({ client, person, phone, size });
  const page = await device.page();
  await start(page, client);
  await entered(page);
  return { device, page, person };
}

/** 开始用飞书登录：在飞书里打开入口，在浏览器里点按钮。 */
export async function start(page: Page, client: boolean) {
  await page.goto(client ? entry : login);
  if (!client) await button(page, '用飞书登录').click();
}

/** 管理员打开一个人的编辑抽屉。 */
export async function editUser(page: Page, name: string) {
  await page.goto(`${origin}/#/app/opm/user/list`);
  const search = page.getByPlaceholder('搜索姓名或登录名');
  await search.fill(name);
  await search.press('Enter');
  // 电脑上是表格，手机上是一行一个人。
  const rows = page.getByRole('row').or(page.getByRole('listitem'));
  await expect(rows.filter({ hasText: name }).first()).toBeVisible();
  // 等到只剩要找的人。
  await expect(rows.filter({ hasText: '合成上级' })).toHaveCount(0);
  await page.locator('[data-testid="edit"]:visible').first().click();
}

/** 本人退出。 */
export async function leave(page: Page) {
  await choose(page, '退出');
  await button(page, /确\s?认/).click();
  await expect(page).toHaveURL(/#\/auth\/login/);
}

/** 页面上的说明。输入框自己的提示也是这个角色，所以按文字找。 */
export async function told(page: Page, text: string) {
  const notice = page.getByRole('alert').filter({ hasText: text });
  await expect(notice).toBeVisible();
}

/** 截图给人看，同时核对没有超出屏幕。 */
export async function shot(page: Page, name: string, within?: string) {
  await page
    .getByText('登录成功', { exact: true })
    .waitFor({ state: 'hidden' });
  await fits(page, within);
  const folder = process.env.FEISHU_SHOTS;
  if (folder) await page.screenshot({ path: join(folder, `${name}.png`) });
}
