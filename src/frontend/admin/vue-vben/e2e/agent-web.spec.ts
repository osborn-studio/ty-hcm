// 短码允许页、「AI 工具」页、管理员撤销和待办网址的浏览器检查。
// 后端和飞书授权页都是替身，不访问任何外部地址。先在本机起前端，变量和飞书检查相同。
import type { BrowserContext, Locator, Page, Route } from '@playwright/test';

import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

const origin = process.env.AGENT_WEB ?? 'http://127.0.0.1:5793';
const authorize = 'https://auth.example.test/authorize'; // 虚构的授权页
const code = 'BCDF-GHJL'; // 虚构的短码
const secrets = /BCDF|GHJL|typed-pw|oshrm_pat_/; // 不能留在地址、存储和日志里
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

// 一次接口请求。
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

/** 服务器的拒绝，正文里带一句不该显示的原文。 */
const refuse = (status: number, reason: string, headers = {}): Reply => ({
  body: { code: status, message: '服务器原文', reason },
  headers,
  status,
});
/** 虚构令牌，名字用来区分是谁登录的。 */
const tokens = (name: string) => ({
  access_token: `token-${name}`,
  expires_in: '900',
  refresh_expires_in: '86400',
  refresh_token: `renew-${name}`,
});

/** 按服务器下发的格式造一页菜单。 */
const entry = (name: string, path: string, title: string) => ({
  component: `${path.slice(1)}/index.vue`,
  meta: { title },
  name,
  path,
});
/** 普通成员的菜单：工作台两页、用户管理、选账套。 */
const member = {
  component: 'BasicLayout',
  meta: { title: '人事' },
  name: 'Hr',
  path: '/app',
  children: [
    entry('Pending', '/app/workbench/pending', '我的待办'),
    entry('Handled', '/app/workbench/handled', '我已办理'),
    entry('Users', '/app/opm/user/list', '用户管理'),
    entry('Books', '/app/books', '选择账套'),
  ],
};
/** 入职专用账号只有本人入口。 */
const newcomer = {
  component: 'BasicLayout',
  meta: { title: '本人' },
  name: 'EntryHome',
  path: '/app',
  redirect: '/app/my-entry',
  children: [entry('MyEntry', '/app/my-entry', '我的入职')],
};

// 一台登录过的电脑。
const device = {
  book: '模拟一账套',
  channel: 'cli',
  createdAt: '2027-01-01T01:00:00Z',
  deviceName: '模拟电脑甲',
  expiresAt: '2027-01-31T01:00:00Z',
  id: '9007199254740997',
  lastUsedAt: '2027-01-01T02:30:00Z',
  scopes: ['profile:self', 'todo:self', 'org:read'],
  status: 'ACTIVE',
};
const devices = [
  device,
  // 名字很长，用来看手机上会不会撑宽。
  {
    ...device,
    book: '',
    channel: 'mcp',
    deviceName: 'a-very-long-computer-name-without-any-space-0123456789',
    id: '2',
    lastUsedAt: '',
    scopes: ['profile:self'],
  },
  { ...device, deviceName: '模拟电脑丙', id: '3', status: 'INVALID' },
];
// 管理员要查看的账号。
const person = {
  id: 12,
  realname: '示例乙',
  status: 'NORMAL',
  username: 'sample_b',
  version: '1',
};
/** 一张待办。事项用页面不认识的名称，只看打开了哪一张。 */
const ticket = (caseId: string) => ({
  actions: ['APPROVE', 'RETURN'],
  caseId,
  content: `模拟内容 ${caseId}`,
  employeeName: `模拟员工 ${caseId}`,
  kind: 'SAMPLE',
  progress: 'SUBMIT',
  revision: 1,
  title: '模拟事项',
  version: '1',
});

/** 模拟后端。用例只改关心的接口。 */
class Backend {
  calls: Call[] = []; // 前端发出的接口请求
  external: string[] = []; // 本机以外的请求，正常应为空
  logs: string[] = []; // 浏览器日志
  routes: Record<string, (call: Call) => Reply> = {
    'agent-logins/decide': ({ body }) => ({
      body: { decision: body.decision },
    }),
    // 时间按浏览器现在的时间给，剩余时间才有意义。
    'agent-logins/view': () => ({
      body: {
        books: [
          {
            bookId: '11',
            name: '模拟一账套',
            scopes: ['todo:self', 'org:read', 'position:read'],
          },
          { bookId: '22', name: '模拟二账套', scopes: ['todo:self'] },
        ],
        // 来源和名字由对方自报。
        channel: 'cli',
        deviceName: '模拟电脑甲',
        expiresAt: new Date(Date.now() + 540_000).toISOString(),
        profile: true,
        startedAt: new Date(Date.now() - 60_000).toISOString(),
      },
    }),
    'agent-tokens/list': () => ({ body: { enabled: true, items: devices } }),
    'agent-tokens/revoke': ({ body }) => this.revoked(body.id),
    // 待办按页返回，和真实接口一样只给本人的。
    'enterprise-personnel/approvals/desk': ({ body }) => this.desk(body),
    // 管理员看到的清单。
    'enterprise-users/agent-tokens/list': () => ({
      body: { enabled: true, items: devices },
    }),
    'enterprise-users/agent-tokens/revoke': ({ body }) => this.revoked(body.id),
    // 飞书授权用虚构的地址和编号。
    'feishu/begin': () => ({
      body: {
        authorizeUrl: `${authorize}?state=state-a`,
        expiresIn: '300',
        state: 'state-a',
      },
    }),
    'feishu/login': () => ({
      body: { outcome: 'SIGNED_IN', tokens: tokens('feishu') },
    }),
    'feishu/status': () => ({ body: { appId: 'app-sample', enabled: true } }),
    login: () => ({ body: tokens('a') }),
    // 不同令牌是不同的人。
    me: ({ token }) => ({
      body: {
        homePath: '/app/workbench/handled',
        id: token.length,
        realname: token === 'token-other' ? '示例丁' : '示例甲',
        username: 'sample',
      },
    }),
    // 默认能管用户。
    'perm-codes': () => ({
      body: { codes: ['directory:user:read', 'directory:user:write'] },
    }),
    routes: () => ({ body: { items: [member] } }),
    users: () => ({ body: { total: '1', items: [person] } }),
  };
  // 共 45 张，要翻页才能找全。
  tickets = Array.from({ length: 45 }, (_, index) => ticket(`${index + 1}`));

  /** 本机页面放行，接口用替身，其他地址一律拦下。 */
  private answer(route: Route) {
    const url = new URL(route.request().url());
    if (url.href.startsWith(authorize))
      return route.fulfill({
        body: '<p>授权页替身</p>',
        contentType: 'text/html; charset=utf-8',
      });
    // 记下来，用例最后核对一个都没有。
    if (url.origin !== origin && !/^(?:blob|data):$/.test(url.protocol)) {
      this.external.push(url.origin);
      return route.abort();
    }
    const path = url.pathname.split('/admin/v1/')[1];
    return path ? this.reply(route, path) : route.continue();
  }

  /** 我的待办，按页返回。 */
  private desk(body: Call['body']): Reply {
    const { page = 1, pageSize = 20 } = body as Record<string, number>;
    const all = body.tab === 'pending' ? this.tickets : [];
    return {
      body: {
        snapshot: 's-1',
        total: String(all.length),
        zone: 'Asia/Shanghai',
        items: all.slice((page - 1) * pageSize, page * pageSize),
      },
    };
  }

  /** 记下请求并按用例返回。没有设定的接口返回空清单。 */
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

  /** 撤销一台以后的清单。 */
  private revoked(id: unknown): Reply {
    const items = devices.map((item) =>
      item.id === id ? { ...item, status: 'REVOKED' } : item,
    );
    return { body: { enabled: true, items } };
  }

  /** 接管全部请求。 */
  async attach(context: BrowserContext) {
    context.on('console', (item) => this.logs.push(item.text()));
    await context.route('**/*', (route) => this.answer(route));
    return this;
  }

  /** 找出某个接口收到的全部内容。 */
  sent(path: string) {
    return this.calls
      .filter((call) => call.path === path)
      .map(({ body }) => body);
  }
}

/** 截图留给人看。等提示消失、动画结束。 */
async function shot(page: Page, name: string) {
  await page
    .getByText('登录成功', { exact: true })
    .waitFor({ state: 'hidden' });
  await page.waitForTimeout(600);
  const folder = process.env.AGENT_SHOTS;
  if (folder) await page.screenshot({ path: join(folder, `${name}.png`) });
}

/**
 * 没有横向滚动，看得见的输入框和按钮都完整落在屏幕宽度里。
 * 打开抽屉时只看抽屉：后面的表格本来就能左右滑动，这时也点不到。
 */
async function fits(page: Page, area = page.locator('body')) {
  await page.waitForTimeout(600);
  const bad = await area.evaluate((root) => {
    const width = document.documentElement.clientWidth;
    const wide = document.documentElement.scrollWidth > width;
    // 收起来的面板宽度是 0，里面的按钮本来就看不到。
    const folded = (item: Element | null): boolean =>
      !!item && (item.clientWidth === 0 || folded(item.parentElement));
    const cut = [...root.querySelectorAll('input,button,textarea,dd,code')]
      .filter((item) => !folded(item.parentElement))
      .map((item) => ({ box: item.getBoundingClientRect(), item }))
      .filter(({ box }) => box.width > 0 && box.height > 0)
      .filter(({ box }) => box.left < 0 || box.right > width + 0.5)
      .map(({ item }) => item.outerHTML.slice(0, 80));
    return wide ? ['横向滚动', ...cut] : cut;
  });
  expect(bad).toEqual([]);
}

/** 这组页面自己的按钮，高度不小于 44 像素，手机上好点。 */
async function tall(area: Locator) {
  const heights = await area
    .locator('button:visible')
    .evaluateAll((items) =>
      items.map((item) => item.getBoundingClientRect().height),
    );
  expect(heights.length).toBeGreaterThan(0);
  expect(Math.min(...heights)).toBeGreaterThanOrEqual(44);
}

/** 这组页面自己的内容，不含外框。 */
const body = (page: Page) => page.locator('.os-page');
/** 英文界面：没有漏翻译、全角括号和少掉的空格，说明不从单词中间断开。 */
async function english(page: Page) {
  const texts = await body(page).allInnerTexts();
  // 虚构的名字本来就是中文。
  expect(texts.join('\n').replaceAll(/(?:模拟|示例)\S+/g, '')).not.toMatch(
    /[\p{Script=Han}（）]|agent\.|\.[A-Z]/u,
  );
  // 短词放得下一行，就不该从中间断开。
  for (const word of ['(self-reported)', 'Command line']) {
    const part = page.getByText(word, { exact: true }).first();
    const lines = await part.evaluate((item) => item.getClientRects().length);
    expect(lines, word).toBe(1);
  }
}

/** 本标签页能退回去的全部地址，连成一段。 */
async function visited(page: Page) {
  const tab = await page.context().newCDPSession(page);
  const { entries } = await tab.send('Page.getNavigationHistory');
  return entries.map(({ url }) => url).join('\n');
}

/** 短码、口令和令牌不在地址、历史、存储和日志里，也没有外部请求。 */
async function clean(page: Page, backend: Backend) {
  expect(backend.external).toEqual([]);
  const kept = await page.evaluate(() =>
    JSON.stringify([{ ...localStorage }, { ...sessionStorage }]),
  );
  const places = [page.url(), kept, ...backend.logs, await visited(page)];
  expect(places.join('\n')).not.toMatch(secrets);
}

/** 新开一个浏览器环境。 */
const start = (page: Page) => new Backend().attach(page.context());
/** 在登录页输入账号口令并提交。 */
async function submit(page: Page) {
  await page.locator('input').first().fill('sample');
  await page.locator('input[type=password]').fill('typed-pw');
  await page.locator('input[type=password]').press('Enter');
}

const link = `${origin}/agent-login?code=${code}`; // 命令行给出的网址
const allowPage = `${origin}/#/agent-login`;
const toolsPage = `${origin}/#/app/ai-tools`;
const todo = `${origin}/#/app/workbench/pending`;
const users = `${origin}/#/app/opm/user/list`;
const home = `${origin}/#/app/workbench/handled`; // 服务器给的首页
const box = (page: Page) => page.locator('#agent-code');
const rows = (page: Page) => page.locator('li[data-device]');

/** 按名称找按钮，两个汉字之间可能有空格。 */
const button = (area: Locator | Page, name: string) =>
  area.getByRole('button', {
    name: new RegExp(`^${[...name].join(String.raw`\s?`)}$`),
  });
/** 打开网址并用口令登录。 */
async function arrive(page: Page, url = link) {
  await page.goto(url);
  await submit(page);
}
/** 打开头像菜单。 */
const avatar = (page: Page) => page.locator('.shell-me button').first().click();

for (const [name, viewport] of Object.entries(sizes)) {
  test.describe(`宽度 ${name}`, () => {
    test.use({ viewport });

    test('短码网址：口令登录后回来，核对、选择、允许', async ({ page }) => {
      const backend = await start(page);
      await page.goto(link);
      // 先到登录页，地址里没有短码。
      await expect(page.locator('input[type=password]')).toBeVisible();
      await clean(page, backend);
      await submit(page);
      await expect(page).toHaveURL(allowPage);
      await expect(box(page)).toHaveValue(code);
      // 不自动查。
      expect(backend.sent('agent-logins/view')).toEqual([]);
      await clean(page, backend);
      await fits(page);
      await shot(page, `${name}-01-输入短码`);

      // 查看以后核对电脑。
      await button(page, '查看').click();
      await expect(page.getByText('模拟电脑甲')).toBeVisible();
      await expect(page.getByText('对方自报').first()).toBeVisible();
      await expect(page.getByText('只允许你自己刚刚发起的登录')).toBeVisible();
      expect(backend.sent('agent-logins/decide')).toEqual([]);
      await fits(page);
      await shot(page, `${name}-02-核对电脑`);

      // 选第一个账套，勾组织，再换成没有组织权限的账套。
      await page.locator('.ant-select').click();
      await page.getByTitle('模拟一账套').click();
      await page.getByRole('checkbox', { name: '本人待办' }).check();
      await page.getByRole('checkbox', { name: '组织' }).check();
      await page.locator('.ant-select').click();
      await page.getByTitle('模拟二账套').click();
      await expect(page.getByText('已取消：组织')).toBeVisible();
      await button(page, '允许').scrollIntoViewIfNeeded();
      await fits(page);
      await tall(body(page));
      await shot(page, `${name}-03-换账套后`);

      // 允许以后回到终端。
      await button(page, '允许').click();
      await expect(page.getByText('请回到终端')).toBeVisible();
      // 没有组织这一项，天数是默认的。
      expect(backend.sent('agent-logins/decide')).toEqual([
        {
          bookId: '22',
          days: 30,
          decision: 'ALLOW',
          // 每次提交都带编号，重试才认得出。
          requestKey: expect.stringMatching(/^[\da-f-]{36}$/),
          scopes: ['profile:self', 'todo:self'],
          userCode: code,
        },
      ]);
      await fits(page);
      await shot(page, `${name}-04-已允许`);
      await clean(page, backend);
    });

    // 平时从头像菜单进来。
    test('从头像菜单进「AI 工具」页，撤销一台', async ({ page }) => {
      const backend = await start(page);
      await arrive(page, home);
      await expect(page).toHaveURL(home);
      await avatar(page);
      await page.getByRole('menuitem', { name: 'AI 工具' }).click();
      await expect(page).toHaveURL(toolsPage);
      await expect(page.getByText('oshrm login')).toBeVisible();
      await expect(rows(page)).toHaveCount(3);
      // 位置说明不重复写两遍，只在页面标题里写一次。
      const places = page
        .getByText('AI 工具', { exact: true })
        .locator('visible=true');
      await expect(places).toHaveCount(1);
      await expect(places).toHaveRole('heading');
      await fits(page);
      await shot(page, `${name}-05-AI工具页`);
      // 撤销要确认。
      const first = rows(page).first();
      await first.scrollIntoViewIfNeeded();
      await tall(first);
      await button(first, '撤销').click();
      const dialog = page.getByRole('dialog');
      await expect(dialog).toContainText('撤销后马上生效');
      await fits(page);
      await tall(dialog.locator('.ant-modal-footer'));
      await shot(page, `${name}-06-确认撤销`);
      // 确认以后才真的撤销。
      await button(dialog, '撤销').click();
      await expect(first).toContainText('已撤销');
      expect(backend.sent('agent-tokens/revoke')[0]?.id).toBe(device.id);
      await shot(page, `${name}-07-撤销后`);
      await clean(page, backend);
    });

    // 原因必填，由管理员写。
    test('管理员在用户管理里查看，填原因后撤销', async ({ page }) => {
      const backend = await start(page);
      await arrive(page, users);
      // 手机宽度的表格有两份操作列，点看得见的那份。
      await page.locator('[data-testid="edit"]:visible').last().click();
      await expect(page.getByText('2 台有效')).toBeVisible();
      await fits(page, page.getByRole('dialog'));
      await shot(page, `${name}-08-用户管理`);
      await button(rows(page).first(), '撤销').click();
      const dialog = page.getByRole('dialog', { name: '撤销这台电脑的登录' });
      // 没有填原因时不能点。
      await expect(button(dialog, '撤销')).toBeDisabled();
      await dialog.locator('textarea').fill('电脑丢了');
      await fits(page, dialog);
      await shot(page, `${name}-09-管理员撤销`);
      await button(dialog, '撤销').click();
      await expect(page.getByText('1 台有效')).toBeVisible();
      // 编号和原因都要带上。
      expect(backend.sent('enterprise-users/agent-tokens/revoke')).toEqual([
        {
          id: device.id,
          reason: '电脑丢了',
          requestKey: expect.stringMatching(/^[\da-f-]{36}$/),
          userId: 12,
        },
      ]);
      await clean(page, backend);
    });

    // AI 工具查到待办后给的网址。
    test('待办网址带编号：打开单据，刷新不再弹出', async ({ page }) => {
      const backend = await start(page);
      await arrive(page, `${todo}?caseId=33`);
      // 第 33 张不在第一页。
      await expect(page).toHaveURL(todo);
      const drawer = page.getByRole('dialog');
      await expect(drawer).toContainText('模拟员工 33');
      await fits(page);
      await shot(page, `${name}-10-待办单据`);
      // 只打开，没有办理。
      const paths = backend.calls.map(({ path }) => path);
      expect(paths.filter((path) => /preview|change/.test(path))).toEqual([]);
      const before = backend.sent('enterprise-personnel/approvals/desk').length;
      await page.reload();
      await expect
        .poll(() => backend.sent('enterprise-personnel/approvals/desk').length)
        .toBe(before + 1);
      await page.waitForTimeout(600);
      await expect(drawer).toHaveCount(0);
      // 不在待办里的只打开列表。
      await page.goto(`${todo}?caseId=999`);
      await expect(
        page.getByText('这张单据不在你当前账套的待办里'),
      ).toBeVisible();
      await expect(page).toHaveURL(todo);
      await expect(drawer).toHaveCount(0);
      await fits(page);
      await shot(page, `${name}-11-不在待办里`);
      expect(await visited(page)).not.toContain('caseId');
      await clean(page, backend);
    });

    // 服务器可能已经收到，也可能没有。
    test('结果不明时锁住选项，原样重试用同一个编号', async ({ page }) => {
      const backend = await start(page);
      const healthy = { ...backend.routes };
      backend.routes['agent-logins/decide'] = () => ({ status: 502 });
      await arrive(page);
      await button(page, '查看').click();
      await button(page, '允许').click();
      await expect(page.getByText('请再点一次「允许」')).toBeVisible();
      await expect(button(page, '拒绝')).toBeDisabled();
      // 说明把按钮往下推了，仍要看得见。
      await expect(button(page, '允许')).toBeInViewport({ ratio: 1 });
      await shot(page, `${name}-16-结果不明`);
      backend.routes = healthy;
      await button(page, '允许').click();
      await expect(page.getByText('请回到终端')).toBeVisible();
      const [first, second, ...more] = backend.sent('agent-logins/decide');
      expect(second).toEqual(first);
      expect(more).toEqual([]);
      await clean(page, backend);
    });

    // 英文通常更长，最容易撑宽。
    test('英文界面没有横向滚动，也没有漏翻译', async ({ page }) => {
      const backend = await start(page);
      await arrive(page);
      await expect(page).toHaveURL(allowPage);
      // 像本人一样从头像菜单切换语言。
      await avatar(page);
      await page.getByRole('menuitem', { name: 'English' }).click();
      // 框架会刷新当前页，填好的短码跟着清空，要重新输入。
      await expect(box(page)).toHaveValue('');
      await box(page).fill(code);
      await button(page, 'Check').click();
      await expect(
        page.getByText('Only allow a sign-in you started yourself just now'),
      ).toBeVisible();
      await fits(page);
      await english(page);
      await shot(page, `${name}-12-英文核对`);
      // 再看「AI 工具」页。
      await page.goto(toolsPage);
      await expect(page.getByText('How to start')).toBeVisible();
      await expect(rows(page)).toHaveCount(3);
      await fits(page);
      await english(page);
      await shot(page, `${name}-13-英文AI工具页`);
      await clean(page, backend);
    });
  });
}

// 离开本页，内存里的短码会丢，要靠暂存。
test('用飞书登录要离开本页，回来后短码还在', async ({ page }) => {
  const backend = await start(page);
  await page.goto(link);
  await page.getByRole('button', { name: '用飞书登录' }).click();
  await expect(page.getByText('授权页替身')).toBeVisible();
  await page.goto(`${origin}/feishu/callback?code=c-1&state=state-a`);
  await expect(page).toHaveURL(allowPage);
  await expect(box(page)).toHaveValue(code);
  // 暂存已经删掉，刷新也不会再出现。
  await clean(page, backend);
  await page.reload();
  await expect(box(page)).toHaveValue('');
});

test('登录已经过期时打开网址，重新登录后回来', async ({ page }) => {
  const backend = await start(page);
  await arrive(page, home);
  await expect(page).toHaveURL(home);
  // 服务器不再认原来的令牌，续期也失败。
  const healthy = { ...backend.routes };
  const expired = () => refuse(401, 'UNAUTHORIZED');
  for (const path of ['me', 'perm-codes', 'refresh-token', 'routes'])
    backend.routes[path] = expired;
  await page.goto(link);
  await expect(page.locator('input[type=password]')).toBeVisible();
  backend.routes = healthy;
  await submit(page);
  await expect(page).toHaveURL(allowPage);
  await expect(box(page)).toHaveValue(code);
  await clean(page, backend);
});

// 入职专用账号没有成员资料，也没有其他菜单。
test('入职专用账号能走到这一页，由服务器说明不能用', async ({ page }) => {
  const backend = await start(page);
  backend.routes.routes = () => ({ body: { items: [newcomer] } });
  backend.routes['agent-logins/view'] = () => refuse(403, 'AGENT_ENTRY_ONLY');
  await arrive(page);
  await expect(page).toHaveURL(allowPage);
  await expect(box(page)).toHaveValue(code);
  await button(page, '查看').click();
  await expect(page.getByRole('alert')).toContainText('正式入职后才能用');
  await shot(page, 'desktop-14-入职专用账号');
  // 403 没有让登录退出，别的页面仍回到本人入口。
  await page.goto(users);
  await page.reload();
  await expect(page).toHaveURL(`${origin}/#/app/my-entry`);
});

// 这类账号平时会被转去选账套。
test('没有选账套的人能走到这一页，切到终端再回来不会丢', async ({ page }) => {
  const backend = await start(page);
  backend.routes['perm-codes'] = () => ({
    body: { codes: ['hcm:books:enabled', 'hcm:books:required'] },
  });
  const { 'agent-logins/view': view } = backend.routes;
  backend.routes['agent-logins/view'] = (call) => ({
    body: { ...view?.(call).body, books: [] },
  });
  await arrive(page);
  await expect(page).toHaveURL(allowPage);
  await button(page, '查看').click();
  // 没有账套权限的人只有本人资料一项。
  await expect(page.getByRole('checkbox')).toHaveCount(1);
  await expect(page.locator('.ant-select')).toHaveCount(0);
  // 模拟切到终端再切回来。
  for (const hidden of [true, false])
    await page.evaluate((value) => {
      Object.defineProperty(document, 'hidden', { configurable: true, value });
      document.dispatchEvent(new Event('visibilitychange'));
    }, hidden);
  await expect(page.getByText('模拟电脑甲')).toBeVisible();
  await expect(page).toHaveURL(allowPage);
  await shot(page, 'desktop-15-没有账套');
  // 别的页面仍要先选账套。
  await page.goto(todo);
  await expect(page).toHaveURL(`${origin}/#/app/books`);
});

/** 一直按 Tab，直到焦点落在要找的元素上。 */
async function reach(page: Page, target: Locator) {
  for (let count = 0; count < 80; count++) {
    const here = await target.evaluate(
      (item) => item === document.activeElement,
    );
    if (here) return;
    await page.keyboard.press('Tab');
  }
  throw new Error('按 Tab 走不到');
}

// 全程不用鼠标。
test('只用键盘完成查看、选择、允许和撤销', async ({ page }) => {
  const backend = await start(page);
  await arrive(page);
  await expect(page).toHaveURL(allowPage);
  await reach(page, box(page));
  await page.keyboard.press('Enter');
  // 焦点自动到结果标题，读屏从这里接着读。
  const heading = page.getByRole('heading', { name: '核对这台电脑' });
  await expect(heading).toBeFocused();
  await reach(page, page.locator('#agent-book'));
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await reach(page, page.getByRole('checkbox', { name: '本人待办' }));
  await page.keyboard.press('Space');
  // 单选用方向键换。
  await reach(page, page.getByRole('radio', { name: '30 天' }));
  await page.keyboard.press('ArrowLeft');
  await reach(page, button(page, '允许'));
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: '已允许' })).toBeFocused();
  expect(backend.sent('agent-logins/decide')[0]).toMatchObject({
    days: 7,
    scopes: ['profile:self', 'todo:self'],
  });
  // 接着去撤销。
  await reach(page, page.getByRole('button', { name: '打开「AI 工具」页' }));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(toolsPage);
  await reach(page, button(rows(page).first(), '撤销'));
  await page.keyboard.press('Enter');
  await reach(page, button(page.getByRole('dialog'), '撤销'));
  await page.keyboard.press('Enter');
  await expect(rows(page).first()).toContainText('已撤销');
});

// 三种失败各有下一步。
test('输错太多次写明等多久，没有开启时找系统管理员', async ({ page }) => {
  const backend = await start(page);
  backend.routes['agent-logins/view'] = () =>
    refuse(429, 'AGENT_CODE_LIMITED', { 'retry-after': '540' });
  await arrive(page);
  await button(page, '查看').click();
  await expect(page.getByRole('alert')).toContainText('请 9 分钟后再试');
  await shot(page, 'desktop-17-输错太多次');
  // 说明里没有服务器原文。
  await expect(page.getByText('服务器原文')).toHaveCount(0);
  backend.routes['agent-logins/view'] = () => refuse(503, 'AGENT_DISABLED');
  await button(page, '查看').click();
  await expect(page.getByRole('alert')).toContainText('系统管理员');
  // 短码不对、过期、已处理是同一句话。
  backend.routes['agent-logins/view'] = () => refuse(404, 'AGENT_CODE_INVALID');
  await button(page, '查看').click();
  await expect(page.getByRole('alert')).toContainText('短码不对或已过期');
});

// 共用电脑时，下一个人不能看到上一个人的内容。
test('换账号登录后不留短码和选择', async ({ page }) => {
  const backend = await start(page);
  await arrive(page);
  await button(page, '查看').click();
  await expect(page.getByText('模拟电脑甲')).toBeVisible();
  // 本人退出，换一个人登录。
  await avatar(page);
  await page.getByRole('menuitem', { name: /退出/ }).click();
  await page.getByRole('button', { name: /确\s?认/ }).click();
  await expect(page.locator('input[type=password]')).toBeVisible();
  backend.routes.login = () => ({ body: tokens('other') });
  await submit(page);
  await expect(page).toHaveURL(home);
  await page.goto(allowPage);
  await expect(page.getByText('当前账号：示例丁')).toBeVisible();
  await expect(box(page)).toHaveValue('');
  await clean(page, backend);
});

// 常见于命令行又发起了一次。
test('页面开着时在地址栏粘贴新网址，换成新短码', async ({ page }) => {
  const backend = await start(page);
  await arrive(page);
  await button(page, '查看').click();
  await expect(page.getByText('模拟电脑甲')).toBeVisible();
  // 只改 # 后面的部分，页面不会重新加载。
  await page.evaluate(() => {
    window.location.hash = '#/agent-login?code=MNPQ-RSTV';
  });
  await expect(box(page)).toHaveValue('MNPQ-RSTV');
  await expect(page).toHaveURL(allowPage);
  await clean(page, backend);
  expect(await visited(page)).not.toContain('MNPQ');
});

// 入口靠这份清单，读不到就不显示。
test('清单查询失败时没有入口，别的菜单照常', async ({ page }) => {
  const backend = await start(page);
  backend.routes['agent-tokens/list'] = () => ({ status: 503 });
  await arrive(page, home);
  await expect(page).toHaveURL(home);
  await avatar(page);
  const item = (name: RegExp | string) => page.getByRole('menuitem', { name });
  await expect(item('解除飞书绑定')).toBeVisible();
  await expect(item('AI 工具')).toHaveCount(0);
  await expect(item(/退出/)).toBeVisible();
});

// 有没有权限以服务器为准。
test('没有用户管理权限时，编辑抽屉里没有这一块', async ({ page }) => {
  const backend = await start(page);
  const path = 'enterprise-users/agent-tokens/list';
  backend.routes[path] = () => refuse(403, 'ACCOUNT_FORBIDDEN');
  await arrive(page, users);
  await page.locator('[data-testid="edit"]:visible').last().click();
  await expect(page.getByText('没有绑定飞书')).toBeVisible();
  await expect.poll(() => backend.sent(path).length).toBe(1);
  await expect(page.getByText('AI 工具登录')).toHaveCount(0);
});
