// 飞书登录前端的浏览器检查。后端、飞书脚本和授权页全是替身，不访问任何外部地址。
// 先在本机起前端：VITE_AES_KEY 用随机值，VITE_FEISHU_SDK_URL 用下面的 sdk 地址。
import type { BrowserContext, Page, Route } from '@playwright/test';

import { Buffer } from 'node:buffer';
import { createHash } from 'node:crypto';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

const origin = process.env.FEISHU_WEB ?? 'http://127.0.0.1:5790';
const sdk = 'https://sdk.example.test/h5-js-sdk-1.0.0.js'; // 虚构的脚本地址
const authorize = 'https://auth.example.test/authorize'; // 虚构的授权页
const inside =
  'Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36 Lark/7.2.0';
const sizes = {
  desktop: { height: 800, width: 1366 },
  mobile: { height: 812, width: 375 },
};
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
  viewport: sizes.desktop,
});
test.setTimeout(90_000);

// 一次请求留下的内容。
interface Call {
  body: Record<string, unknown>;
  path: string;
  token: string;
}
// 替身回复：状态码、正文和响应头。
interface Reply {
  body?: object;
  headers?: Record<string, string>;
  status?: number;
}
type Handler = (call: Call) => Reply;

/** 虚构令牌。 */
const tokens = (name: string) => ({
  access_token: `token-${name}`,
  expires_in: '900',
  refresh_expires_in: '86400',
  refresh_token: `renew-${name}`,
});
/** 服务器的拒绝。 */
const refuse = (reason: string, more: object = {}): Reply => ({
  body: { code: 403, message: '服务器原文', reason, ...more },
  status: 403,
});
const signedIn = (name: string): Reply => ({
  body: { outcome: 'SIGNED_IN', tokens: tokens(name) },
});
// 已确认飞书身份，但没有绑定 HR 账号。
const unbound: Reply = {
  body: {
    bindPage: {
      attempts: 5,
      displayName: '示例甲',
      expiresIn: '300',
      ticket: 'ticket-secret',
    },
    outcome: 'BIND_REQUIRED',
  },
};

// 两个真实页面，用来核对「回到原来的页面」。
const menu = {
  component: 'BasicLayout',
  meta: { title: '组织' },
  name: 'Opm',
  path: '/app',
  children: [
    ['Users', '/app/opm/user/list', 'app/opm/user/list/index.vue', '用户管理'],
    ['Orgs', '/app/opm/org_unit', 'app/opm/org_unit/index.vue', '组织管理'],
    // 按服务器下发的菜单格式生成。
  ].map(([name, path, component, title]) => ({
    component,
    meta: { title },
    name,
    path,
  })),
};
const person = {
  id: 12,
  realname: '示例乙',
  status: 'NORMAL',
  username: 'sample_b',
  version: '1',
};

/** 模拟后端。用例只改关心的接口，其余按正常登录返回。 */
class Backend {
  calls: Call[] = []; // 前端发出的接口请求
  external: string[] = []; // 本机以外的请求，正常应为空
  logs: string[] = []; // 浏览器日志
  routes: Record<string, Handler> = {
    'enterprise-users/feishu/read': () => ({
      body: { linked: true, linkedAt: '2027-01-01T00:30:00Z', linkId: 31 },
    }),
    // 只有浏览器方式才返回授权地址。
    'feishu/begin': ({ body }) => ({
      body: {
        expiresIn: '300',
        state: 'state-secret',
        ...(body.mode === 'BROWSER'
          ? { authorizeUrl: `${authorize}?state=state-secret` }
          : {}),
      },
    }),
    'feishu/login': () => signedIn('a'),
    'feishu/status': () => ({ body: { appId: 'app-sample', enabled: true } }),
    login: () => ({ body: tokens('password') }),
    // 以下是登录后的公共接口。
    me: ({ token }) => ({
      body: {
        homePath: '/app/opm/org_unit',
        id: token.length,
        realname: '示例甲',
        username: 'sample',
      },
    }),
    'perm-codes': () => ({
      body: { codes: ['directory:user:read', 'directory:user:write'] },
    }),
    routes: () => ({ body: { items: [menu] } }),
    users: () => ({ body: { total: '1', items: [person] } }),
  };
  /** 飞书脚本替身：直接给出登录码。 */
  script = `window.h5sdk={ready:(f)=>f()};window.tt={requestAccess:(o)=>o.success({code:'code-secret'})};`;
  scripts = 0; // 飞书脚本请求次数

  /** 本机页面放行，接口用替身，其他地址一律拦下。 */
  private answer(route: Route) {
    // 先认两个虚构的飞书地址。
    const url = new URL(route.request().url());
    if (url.href === sdk) return this.sendScript(route);
    if (url.href.startsWith(authorize))
      return route.fulfill({
        body: '<p>授权页替身</p>',
        contentType: 'text/html; charset=utf-8',
      });
    if (url.origin !== origin && !/^(?:blob|data):$/.test(url.protocol)) {
      this.external.push(url.origin);
      return route.abort();
    }
    const path = url.pathname.split('/admin/v1/')[1];
    return path ? this.reply(route, path) : route.continue();
  }

  /** 记下请求并按用例返回。没有设定的列表接口返回空。 */
  private reply(route: Route, path: string) {
    const request = route.request();
    const token = request.headers().authorization?.replace('Bearer ', '') ?? '';
    const call = { body: request.postDataJSON() ?? {}, path, token };
    this.calls.push(call);
    const answer = this.routes[path]?.(call) ?? { body: { items: [] } };
    return route.fulfill({
      headers: answer.headers,
      json: answer.body ?? {},
      status: answer.status ?? 200,
    });
  }

  /** 返回飞书脚本替身，空内容表示加载失败。 */
  private sendScript(route: Route) {
    this.scripts += 1;
    return this.script
      ? route.fulfill({ body: this.script, contentType: 'text/javascript' })
      : route.abort();
  }

  /** 接管全部请求。 */
  async attach(context: BrowserContext) {
    context.on('console', (item) => this.logs.push(item.text()));
    await context.route('**/*', (route) => this.answer(route));
  }

  /** 找出某个接口的全部请求。 */
  sent(path: string) {
    return this.calls.filter((call) => call.path === path);
  }
}

/** 截图留给人看。 */
async function shot(page: Page, name: string) {
  const folder = process.env.FEISHU_SHOTS;
  // 「登录成功」会挡住页面上方，等它消失。
  await page
    .getByText('登录成功', { exact: true })
    .waitFor({ state: 'hidden' });
  // 等动画结束，截到的才是本人看到的样子。
  await page.waitForTimeout(600);
  if (folder) await page.screenshot({ path: join(folder, `${name}.png`) });
}

/** 等进场动画结束。表单从右侧移入，动画中间量到的位置不算数。 */
async function settled(page: Page) {
  await page.waitForFunction(() =>
    document.getAnimations().every((item) => {
      // 一直转的加载图标没有结束时间，不等它。
      const end = item.effect?.getComputedTiming().endTime;
      return end === Infinity || item.playState !== 'running';
    }),
  );
}

/** 没有横向滚动，可见的输入框和按钮都完整落在屏幕宽度里。 */
async function fits(page: Page) {
  await settled(page);
  const bad = await page.evaluate(() => {
    const width = document.documentElement.clientWidth;
    const wide = document.documentElement.scrollWidth > width;
    // 收起来的面板宽度是 0，里面的按钮本来就看不到。
    const folded = (item: Element | null): boolean =>
      !!item && (item.clientWidth === 0 || folded(item.parentElement));
    const cut = [...document.querySelectorAll('input,button,textarea')]
      .filter((item) => !folded(item.parentElement))
      .map((item) => ({ box: item.getBoundingClientRect(), item }))
      .filter(({ box }) => box.width > 0 && box.height > 0)
      .filter(({ box }) => box.left < 0 || box.right > width + 0.5)
      .map(({ item }) => item.outerHTML.slice(0, 80));
    return wide ? ['横向滚动', ...cut] : cut;
  });
  expect(bad).toEqual([]);
}

/** 读取本地保存的全部内容。 */
function stored(page: Page) {
  return page.evaluate(() =>
    JSON.stringify([{ ...localStorage }, { ...sessionStorage }]),
  );
}

/** 共同检查：没有外部请求，凭据不进日志、存储和地址。 */
async function clean(page: Page, backend: Backend) {
  expect(backend.external).toEqual([]);
  const places = [page.url(), await stored(page), ...backend.logs].join('\n');
  expect(places).not.toMatch(/code-secret|state-secret|ticket-secret|typed-pw/);
}

/** 新开一个浏览器环境。 */
async function start(context: BrowserContext, change: Partial<Backend> = {}) {
  const backend = new Backend();
  Object.assign(backend, change);
  await backend.attach(context);
  return backend;
}

/** 在登录页或绑定页输入账号口令并提交。 */
async function submit(page: Page) {
  await page.locator('input').first().fill('sample');
  await page.locator('input[type=password]').fill('typed-pw');
  await page.locator('input[type=password]').press('Enter');
}

const home = `${origin}/#/app/opm/org_unit`; // 服务器给的首页
const users = `${origin}/#/app/opm/user/list`; // 登录前想打开的页面
const entry = `${origin}/feishu/entry`; // 在飞书里打开
const button = (page: Page, name: string) => page.getByRole('button', { name });

for (const [name, viewport] of Object.entries(sizes)) {
  test.describe(`宽度 ${name}`, () => {
    test.use({ viewport });

    test('浏览器授权：按钮、跳转、回来后回到原页面', async ({ page }) => {
      const backend = await start(page.context());
      await page.goto(users);
      await expect(button(page, '用飞书登录')).toBeVisible();
      await fits(page);
      await shot(page, `${name}-01-登录页`);
      await button(page, '用飞书登录').click();
      await expect(page.getByText('授权页替身')).toBeVisible();
      // 请求里只有摘要。
      const challenge = backend.sent('feishu/begin')[0]?.body.codeChallenge;
      await page.goto(
        `${origin}/feishu/callback?code=code-secret&state=state-secret`,
      );
      await expect(page).toHaveURL(users);
      const sent = backend.sent('feishu/login');
      expect(sent).toHaveLength(1);
      const digest = createHash('sha256')
        .update(String(sent[0]?.body.codeVerifier))
        .digest();
      expect(Buffer.from(digest).toString('base64url')).toBe(challenge);
      await clean(page, backend);
      // 普通浏览器从头到尾没有请求飞书脚本。
      expect(backend.scripts).toBe(0);
      await shot(page, `${name}-02-登录后回到原页面`);
      // 返回键先回到授权页，飞书可能带着用过的校验值再送回来。
      await page.goBack();
      await expect(page.getByText('授权页替身')).toBeVisible();
      await page.goto(
        `${origin}/feishu/callback?code=code-secret&state=state-secret`,
      );
      await expect(page.getByRole('alert')).toContainText('这次登录无法确认');
      await button(page, '继续使用当前登录').click();
      await expect(page).toHaveURL(home);
      // 没有第二次登录，原来的登录也没有丢。
      expect(backend.sent('feishu/login')).toHaveLength(1);
      await clean(page, backend);
    });

    test('在飞书里首次打开：绑定页、口令不对、绑定成功', async ({
      browser,
    }) => {
      const context = await browser.newContext({ userAgent: inside, viewport });
      const page = await context.newPage();
      const backend = await start(context);
      // 口令先错一次，再输对。
      backend.routes['feishu/login'] = () => unbound;
      backend.routes['feishu/bind'] = () =>
        refuse('FEISHU_BIND_REFUSED', { metadata: { attempts: '4' } });
      await page.goto(entry);
      await expect(page.getByText('当前飞书身份：示例甲')).toBeVisible();
      await fits(page);
      await clean(page, backend);
      await shot(page, `${name}-03-绑定页`);
      // 口令不对时留在本页，写明剩余次数，口令框已清空。
      await submit(page);
      await expect(page.getByRole('alert')).toContainText('还可以再试 4 次');
      await expect(page.locator('input[type=password]')).toHaveValue('');
      await expect(page.locator('input').first()).toHaveValue('sample');
      await fits(page);
      await shot(page, `${name}-04-口令不对`);
      // 绑定成功后直接进入首页。
      backend.routes['feishu/bind'] = () => signedIn('a');
      await submit(page);
      await expect(page).toHaveURL(home);
      const bound = backend.sent('feishu/bind')[1]?.body;
      expect(bound?.ticket).toBe('ticket-secret');
      expect(bound?.password).not.toBe('typed-pw');
      await clean(page, backend);
      expect(backend.scripts).toBe(1);
      await context.close();
    });

    // 公司网络可能访问不到飞书脚本。
    test('飞书脚本加载失败：说明原因，口令登录可用', async ({ browser }) => {
      const context = await browser.newContext({ userAgent: inside, viewport });
      const page = await context.newPage();
      const backend = await start(context, { script: '' });
      await page.goto(entry);
      await expect(page.getByRole('alert')).toContainText('飞书登录没有准备好');
      await fits(page);
      await shot(page, `${name}-05-脚本加载失败`);
      await submit(page);
      await expect(page).toHaveURL(home);
      await clean(page, backend);
      await context.close();
    });

    // 用口令登录的管理员。
    test('管理员看绑定状态并解绑', async ({ page }) => {
      const backend = await start(page.context());
      await page.goto(users);
      await submit(page);
      await expect(page).toHaveURL(users);
      // 手机宽度的表格有两份操作列，点看得见的那份。
      await page.locator('[data-testid="edit"]:visible').last().click();
      await expect(page.getByText('已绑定飞书')).toBeVisible();
      await shot(page, `${name}-06-用户管理绑定状态`);
      await page.getByRole('button', { name: /解除绑定/ }).click();
      const dialog = page.getByRole('dialog', { name: '解除飞书绑定' });
      await dialog.locator('textarea').fill('本人换了飞书账号');
      await shot(page, `${name}-07-管理员解绑`);
      backend.routes['enterprise-users/feishu/unbind'] = () => ({
        body: { linked: false },
      });
      await dialog.getByRole('button', { name: /解除绑定/ }).click();
      await expect(page.getByText('没有绑定飞书')).toBeVisible();
      // 带上页面看到的绑定编号。
      expect(backend.sent('enterprise-users/feishu/unbind')[0]?.body).toEqual({
        linkId: 31,
        reason: '本人换了飞书账号',
        userId: 12,
      });
      expect(backend.external).toEqual([]);
    });

    test('本人在头像菜单解绑', async ({ page }) => {
      const backend = await start(page.context());
      await page.goto(users);
      await submit(page);
      await expect(page).toHaveURL(users);
      // 从头像菜单进入。
      await page.getByRole('button', { name: /^本人菜单 / }).click();
      await page.getByRole('menuitem', { name: '解除飞书绑定' }).click();
      const dialog = page.getByRole('dialog', { name: '解除飞书绑定' });
      // 先输错一次。
      const secret = dialog.locator('input[type=password]');
      backend.routes['feishu/unbind'] = () => refuse('FEISHU_PASSWORD_WRONG');
      await secret.fill('typed-pw');
      await dialog.getByRole('button', { name: /解除绑定/ }).click();
      await expect(dialog.getByRole('alert')).toContainText('口令不对');
      await shot(page, `${name}-08-本人解绑口令不对`);
      // 403 没有让现有登录退出。
      await expect(page).toHaveURL(users);
      backend.routes['feishu/unbind'] = () => ({ body: { signedOut: true } });
      await secret.fill('typed-pw');
      await dialog.getByRole('button', { name: /解除绑定/ }).click();
      await expect(page).toHaveURL(`${origin}/#/auth/login`);
      await expect(page.getByText('已解除飞书绑定')).toBeVisible();
      await shot(page, `${name}-09-本人解绑后`);
      await clean(page, backend);
    });
  });
}

test('没有开启或查询失败时，登录页没有飞书按钮', async ({ page }) => {
  const backend = await start(page.context());
  // 默认就是关闭。
  backend.routes['feishu/status'] = () => ({ body: { enabled: false } });
  await page.goto(users);
  await expect(page.locator('input[type=password]')).toBeVisible();
  await expect.poll(() => backend.sent('feishu/status').length).toBe(1);
  await expect(button(page, '用飞书登录')).toHaveCount(0);
  await shot(page, 'desktop-10-没有开启');
  backend.routes['feishu/status'] = () => ({ status: 503 });
  await page.reload();
  await expect.poll(() => backend.sent('feishu/status').length).toBe(2);
  await expect(button(page, '用飞书登录')).toHaveCount(0);
  // 口令登录照常。
  await submit(page);
  await expect(page).toHaveURL(users);
  expect(backend.external).toEqual([]);
});

// 别人做好的登录链接就是这样。
test('校验值不是本标签页发出的，不发登录请求', async ({ page }) => {
  const backend = await start(page.context());
  await page.goto(`${origin}/feishu/callback?code=code-secret&state=other`);
  await expect(page.getByRole('alert')).toContainText('这次登录无法确认');
  await expect(page).toHaveURL(`${origin}/#/auth/login`);
  expect(backend.sent('feishu/login')).toHaveLength(0);
  await clean(page, backend);
});

// 把应用地址发到电脑上打开。
test('普通浏览器打开飞书入口，去登录页，不加载飞书脚本', async ({ page }) => {
  const backend = await start(page.context());
  await page.goto(entry);
  await expect(button(page, '用飞书登录')).toBeVisible();
  await expect(page).toHaveURL(`${origin}/#/auth/login`);
  expect(backend.scripts).toBe(0);
  expect(backend.sent('feishu/begin')).toHaveLength(0);
});

// 共用手机时，退出后不能又进来。
test('在飞书里退出后停在登录页，刷新也不自动登录', async ({ browser }) => {
  const context = await browser.newContext({ userAgent: inside });
  const page = await context.newPage();
  const backend = await start(context);
  await page.goto(entry);
  await expect(page).toHaveURL(home);
  await page.getByRole('button', { name: /^本人菜单 / }).click();
  await page.getByRole('menuitem', { name: /退出/ }).click();
  await page.getByRole('button', { name: /确\s?认/ }).click();
  await expect(page).toHaveURL(`${origin}/#/auth/login`);
  // 重新加载后也不能自动进入。
  await page.reload();
  await expect(button(page, '用飞书登录')).toBeVisible();
  await page.waitForTimeout(1500);
  // 只有最开始那一次。
  expect(backend.sent('feishu/login')).toHaveLength(1);
  await expect(page).toHaveURL(`${origin}/#/auth/login`);
  await context.close();
});

// 没有登录时直接打开业务页面。
test('在飞书里登录失效后只自动试一次', async ({ browser }) => {
  const context = await browser.newContext({ userAgent: inside });
  const page = await context.newPage();
  const backend = await start(context);
  backend.routes['feishu/login'] = () => refuse('FEISHU_NO_ACCESS');
  await page.goto(users);
  await expect(page.getByRole('alert')).toContainText('没有使用这个应用的权限');
  await shot(page, 'desktop-11-没有权限');
  await page.reload();
  await expect(button(page, '用飞书登录')).toBeVisible();
  await page.waitForTimeout(1500);
  expect(backend.sent('feishu/login')).toHaveLength(1);
  await context.close();
});

// 从飞书工作台再点一次应用。
test('同一个人再次打开：沿用原令牌，其他标签页不动', async ({ browser }) => {
  const context = await browser.newContext({ userAgent: inside });
  const other = await context.newPage();
  const backend = await start(context);
  await other.goto(entry);
  await expect(other).toHaveURL(home);
  await other.evaluate(() => Object.assign(window, { kept: true }));
  const page = await context.newPage();
  backend.routes['feishu/login'] = () => ({ body: { outcome: 'KEPT' } });
  await page.goto(entry);
  await expect(page).toHaveURL(home);
  // 带着原令牌请求，服务器才能认出是同一个人。
  expect(backend.sent('feishu/login')[1]?.token).toBe('token-a');
  await other.bringToFront();
  await other.waitForTimeout(1000);
  expect(await other.evaluate(() => Reflect.get(window, 'kept'))).toBe(true);
  expect(backend.sent('logout')).toHaveLength(0);
  await context.close();
});

test('换了一个人：先退出旧的，旧标签页重新加载', async ({ browser }) => {
  const context = await browser.newContext({ userAgent: inside });
  const other = await context.newPage();
  const backend = await start(context);
  await other.goto(entry);
  await expect(other).toHaveURL(home);
  await other.evaluate(() => Object.assign(window, { kept: true }));
  // 第二个标签页换成另一个人。
  const page = await context.newPage();
  backend.routes['feishu/login'] = () => signedIn('new');
  await page.goto(entry);
  await expect(page).toHaveURL(home);
  expect(backend.sent('logout').map((call) => call.token)).toEqual(['token-a']);
  expect(await stored(page)).toContain('token-new');
  // 旧标签页不能继续显示上一个人的内容。
  await other.bringToFront();
  await expect
    .poll(() => other.evaluate(() => Reflect.get(window, 'kept')))
    .toBeUndefined();
  await context.close();
});

// 飞书切到了别的公司。
test('设备上还有登录、飞书登录又没有完成时，由本人选', async ({ browser }) => {
  const context = await browser.newContext({
    userAgent: inside,
    viewport: sizes.mobile,
  });
  const page = await context.newPage();
  const backend = await start(context);
  await page.goto(entry);
  await expect(page).toHaveURL(home);
  backend.routes['feishu/login'] = () => refuse('FEISHU_TENANT_MISMATCH');
  await page.goto(entry);
  await expect(page.getByRole('alert')).toContainText('只供本公司使用');
  await fits(page);
  await shot(page, 'mobile-12-还有别的登录');
  // 选择退出后回到登录页。
  await button(page, '退出当前登录').click();
  await expect(page).toHaveURL(`${origin}/#/auth/login`);
  expect(backend.sent('logout')).toHaveLength(1);
  await context.close();
});

// 输错太多次。
test('口令登录受限时写明等多久', async ({ page }) => {
  const backend = await start(page.context());
  backend.routes.login = () => ({
    body: { code: 429, message: '服务器原文', reason: 'LOGIN_TOO_FREQUENT' },
    headers: { 'retry-after': '120' },
    status: 429,
  });
  await page.goto(users);
  await submit(page);
  await expect(page.getByText('请 2 分钟后再试')).toBeVisible();
  await shot(page, 'desktop-13-登录受限');
});
