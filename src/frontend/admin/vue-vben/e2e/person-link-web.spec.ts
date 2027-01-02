// 「对应员工」提交和「待核对应」办理的浏览器检查，电脑和手机宽度各走一遍。
// 后端是替身，不访问任何外部地址。先在本机起前端，网址放在 PERSON_LINK_WEB。
import type { BrowserContext, Locator, Page, Route } from '@playwright/test';

import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

const origin = process.env.PERSON_LINK_WEB ?? 'http://127.0.0.1:5795';
const users = `${origin}/#/app/opm/user/list`;
// 姓名、工号、原因和选择凭据不能留在地址、存储和日志里。
const secrets = /示例店员|HC00|入职开通|选错了人|ref-sample|rev-sample/;
const sizes = {
  desktop: { height: 800, width: 1366 },
  mobile: { height: 844, width: 390 },
};
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
  viewport: sizes.desktop,
});
test.setTimeout(120_000);

// 一次接口请求。
interface Call {
  body: Record<string, unknown>;
  path: string;
  query: string;
}
// 替身回复：状态码和正文。
interface Reply {
  body?: object;
  status?: number;
}
type Link = Record<string, unknown>;

// 只有用户管理一页的菜单。
const menu = {
  component: 'BasicLayout',
  meta: { title: '系统管理' },
  name: 'Opm',
  path: '/app/opm',
  children: [
    {
      component: 'app/opm/user/list/index.vue',
      meta: { title: '用户管理' },
      name: 'Users',
      path: '/app/opm/user/list',
    },
  ],
};
// 两个账号：一个还没对应员工，一个已经对应过。
const accounts = [
  { id: 12, realname: '示例店员甲', username: 'sample_a' },
  { id: 13, realname: '示例账号乙', username: 'sample_b' },
].map((row) => ({ ...row, roleIds: [], status: 'NORMAL', version: '1' }));
// 花名册里能选的和不能选的。
const people = [
  {
    name: '示例店员甲',
    position: '接待',
    ref: 'ref-sample-1',
    selectable: true,
    staffNo: 'HC001',
    store: '示例一店',
  },
  {
    name: '示例店员丙',
    position: '店长',
    ref: 'ref-sample-2',
    selectable: true,
    staffNo: 'HC003',
    store: '示例二店',
  },
  { blocked: 'LINKED', name: '示例店员丁', staffNo: 'HC004' },
  { blocked: 'NAME_HIDDEN', staffNo: 'HC005', store: '示例二店' },
];

/** 一份待核申请，默认是别人提交的。 */
const request = (id: string, more: Link = {}): Link => ({
  action: 'BIND',
  assignments: '2',
  canApprove: true,
  canReturn: true,
  delegations: '1',
  employee: people[0],
  id,
  realname: '示例店员甲',
  reason: '入职开通',
  revision: `rev-sample-${id}`,
  source: 'ROSTER',
  state: 'OPEN',
  submittedAt: '2027-01-01T02:00:00Z',
  submitter: '示例管理员一',
  userId: 12,
  username: 'sample_a',
  ...more,
});
// 换人，姓名不同，要先勾选。
const rebind = {
  action: 'REBIND',
  employee: people[1],
  nameDiffers: true,
  previousName: '示例店员旧',
  realname: '示例账号乙',
  username: 'sample_b',
};
// 自己提交的只能撤回。
const mine = {
  blocked: 'PERSON_LINK_SAME_PERSON',
  canApprove: false,
  canReturn: false,
  canWithdraw: true,
};

/** 模拟后端。申请放在内存里，办理后换到已处理。 */
class Backend {
  calls: Call[] = []; // 前端发出的接口请求
  external: string[] = []; // 本机以外的请求，正常应为空
  links: Link[] = []; // 全部申请
  logs: string[] = []; // 浏览器日志
  routes: Record<string, (call: Call) => Reply> = {
    books: () => ({
      body: {
        selectedId: '6',
        items: [{ admin: true, id: '6', name: '示例账套' }],
      },
    }),
    'enterprise-users/editor': ({ query }) => this.editor(query),
    'enterprise-users/links': ({ query }) => this.list(query),
    'enterprise-users/links/approve': ({ body }) =>
      this.settle(body, 'APPROVED'),
    'enterprise-users/links/candidates': ({ body }) => this.find(body),
    'enterprise-users/links/return': ({ body }) =>
      this.settle(body, 'RETURNED'),
    'enterprise-users/links/submit': ({ body }) => this.submit(body),
    'enterprise-users/links/withdraw': ({ body }) =>
      this.settle(body, 'WITHDRAWN'),
    login: () => ({
      body: {
        access_token: 'token-a',
        expires_in: '900',
        refresh_expires_in: '86400',
        refresh_token: 'renew-a',
      },
    }),
    me: () => ({
      body: {
        homePath: '/app/opm/user/list',
        id: 1,
        realname: '示例管理员二',
        username: 'sample',
      },
    }),
    'perm-codes': () => ({
      body: {
        codes: [
          'directory:user:read',
          'directory:user:write',
          'hcm:account:manage',
          'hcm:books:enabled',
          'hcm:user:manage',
        ],
      },
    }),
    routes: () => ({ body: { items: [menu] } }),
    users: () => ({ body: { total: '2', items: accounts } }),
  };

  /** 本机页面放行，接口用替身，其他地址一律拦下。 */
  private answer(route: Route) {
    const url = new URL(route.request().url());
    if (url.origin !== origin && !/^(?:blob|data):$/.test(url.protocol)) {
      this.external.push(url.origin);
      return route.abort();
    }
    const path = url.pathname.split('/admin/v1/')[1];
    if (!path) return route.continue();
    const body = route.request().postDataJSON() ?? {};
    const call = { body, path, query: url.search };
    this.calls.push(call);
    // 没有设定的接口返回空清单。
    const reply = this.routes[path]?.(call) ?? { body: { items: [] } };
    return route.fulfill({
      json: reply.body ?? {},
      status: reply.status ?? 200,
    });
  }

  /** 用户详情。第二个账号已经对应过员工。 */
  private editor(query: string): Reply {
    const id = Number(new URLSearchParams(query).get('userId'));
    const row = accounts.find((item) => item.id === id);
    const personKey = id === 13 ? 'person-sample' : '';
    return {
      body: {
        account: { ...row, assignments: '2', personKey, version: '7' },
        guardVersion: '9',
      },
    };
  }

  /** 按姓名或工号的一部分找。 */
  private find({ query = '' }: Call['body']): Reply {
    const items = people.filter((row) =>
      `${row.name ?? ''} ${row.staffNo}`.includes(String(query)),
    );
    return { body: { total: String(items.length), items } };
  }

  /** 按视图分开待核和已处理。 */
  private list(query: string): Reply {
    const open = new URLSearchParams(query).get('view') === 'OPEN';
    const items = this.links.filter((row) => (row.state === 'OPEN') === open);
    return { body: { total: String(items.length), items } };
  }

  /** 办结一份，按钮全部收回。 */
  private settle({ id, reason }: Call['body'], state: string): Reply {
    const handled = {
      canApprove: false,
      canReturn: false,
      canWithdraw: false,
      reviewedAt: '2027-01-01T03:00:00Z',
      reviewer: '示例管理员二',
      reviewReason: reason,
      state,
    };
    this.links = this.links.map((row) =>
      row.id === id ? { ...row, ...handled } : row,
    );
    return { body: { id, state } };
  }

  /** 同一个请求号只留下一份。 */
  private submit({ requestKey }: Call['body']): Reply {
    const id = String(requestKey);
    if (!this.links.some((row) => row.id === id))
      this.links = [...this.links, request(id, mine)];
    return { body: { id, state: 'OPEN' } };
  }

  /** 接管全部请求。 */
  async attach(context: BrowserContext) {
    context.on('console', (item) => this.logs.push(item.text()));
    await context.route('**/*', (route) => this.answer(route));
    return this;
  }

  /** 找出某个接口收到的全部正文。 */
  sent(action: string) {
    const path = `enterprise-users/links/${action}`;
    return this.calls.filter((v) => v.path === path).map(({ body }) => body);
  }
}

// 按测试标识找，以及现在打开的抽屉。
const id = (page: Page, name: string) => page.getByTestId(name);
const review = (page: Page) => page.locator('.ant-drawer-open').last();

/** 截图留给人看。等提示消失、动画结束。 */
async function shot(page: Page, name: string) {
  await page.waitForTimeout(600);
  const folder = process.env.PERSON_LINK_SHOTS;
  if (folder) await page.screenshot({ path: join(folder, `${name}.png`) });
}

/** 没有横向滚动，抽屉里看得见的输入框、按钮和文字都落在屏幕宽度里，按钮的字不溢出。 */
async function fits(page: Page, area: Locator) {
  await page.waitForTimeout(600);
  const bad = await area.evaluate((root) => {
    const width = document.documentElement.clientWidth;
    const cut = [...root.querySelectorAll('input,button,textarea,dd,li,p')]
      .map((item) => ({ box: item.getBoundingClientRect(), item }))
      .filter(({ box }) => box.width > 0 && box.height > 0)
      .filter(({ box }) => box.left < 0 || box.right > width + 0.5)
      .map(({ item }) => item.outerHTML.slice(0, 80));
    const tight = [...root.querySelectorAll('button')]
      .filter((item) => item.scrollWidth > item.clientWidth + 1)
      .map((item) => `字放不下 ${item.textContent}`);
    const wide = document.documentElement.scrollWidth > width;
    return [...(wide ? ['横向滚动'] : []), ...cut, ...tight];
  });
  expect(bad).toEqual([]);
}

/** 手机常见的最窄宽度也放得下，看完换回来。 */
async function narrow(page: Page) {
  const size = page.viewportSize() ?? sizes.mobile;
  await page.setViewportSize({ height: size.height, width: 375 });
  await fits(page, review(page));
  await page.setViewportSize(size);
}

/** 离开前的询问盖住标题下面的整块，不只盖住中间。 */
async function covered(page: Page) {
  const whole = await review(page).locator('.ant-drawer-body').boundingBox();
  expect(whole).not.toBeNull();
  expect(await id(page, 'drawer-discard').boundingBox()).toEqual(whole);
}

/** 手机上按钮高度不小于 44 像素，输入框文字不小于 16 像素。 */
async function easy(area: Locator) {
  const heights = await area
    .locator('button:visible, [data-testid="link-person"] label:visible')
    .evaluateAll((items) =>
      items.map((item) => item.getBoundingClientRect().height),
    );
  expect(heights.length).toBeGreaterThan(0);
  expect(Math.min(...heights)).toBeGreaterThanOrEqual(43.5);
  const fonts = await area
    .locator('input[type=text]:visible, textarea:visible')
    .evaluateAll((items) =>
      items.map((item) => Number.parseFloat(getComputedStyle(item).fontSize)),
    );
  for (const size of fonts) expect(size).toBeGreaterThanOrEqual(16);
}

/** 姓名、工号和原因不在地址、存储和日志里，也没有外部请求。 */
async function clean(page: Page, backend: Backend) {
  expect(backend.external).toEqual([]);
  const kept = await page.evaluate(() =>
    JSON.stringify([{ ...localStorage }, { ...sessionStorage }]),
  );
  const asked = backend.calls.map(({ path, query }) => path + query);
  // 网址里的汉字是转过码的，先还原再找。日志里可能有单独的百分号，不还原。
  const urls = [page.url(), ...asked].map((url) => decodeURIComponent(url));
  expect([kept, ...urls, ...backend.logs].join('\n')).not.toMatch(secrets);
}

/** 登录后停在用户管理。 */
async function start(page: Page, links: Link[] = []) {
  const backend = await new Backend().attach(page.context());
  backend.links = links;
  await page.goto(users);
  await page.locator('input').first().fill('sample');
  await page.locator('input[type=password]').fill('typed-pw');
  await page.locator('input[type=password]').press('Enter');
  await expect(id(page, 'links-open')).toBeVisible({ timeout: 60_000 });
  // 登录提示会盖住抽屉，先等它自己收起。
  await expect(page.getByText('登录成功')).toHaveCount(0, { timeout: 15_000 });
  return backend;
}

/** 从用户详情进入提交页。 */
async function enter(page: Page, row: number) {
  await page.getByTestId('edit').locator('visible=true').nth(row).click();
  await id(page, 'link-open').click();
  await expect(id(page, 'link-query')).toBeVisible();
}

/** 打开待核清单。 */
async function open(page: Page) {
  await id(page, 'links-open').click();
  await expect(id(page, 'link-row').first()).toBeVisible();
}

for (const [name, viewport] of Object.entries(sizes)) {
  test.describe(`宽度 ${name}`, () => {
    test.use({ viewport });
    const phone = name === 'mobile';

    test('首次对应：找人、写原因、核对、提交、到清单撤回', async ({ page }) => {
      const backend = await start(page);
      await page.getByTestId('edit').locator('visible=true').first().click();
      await id(page, 'link-open').scrollIntoViewIfNeeded();
      await shot(page, `${name}-01-用户详情入口`);
      await id(page, 'link-open').click();
      // 先按显示名找，再清空看全部，不能选的写明原因。
      await expect(id(page, 'link-person')).toHaveCount(1);
      await id(page, 'link-query').fill('');
      await id(page, 'link-search').click();
      await expect(id(page, 'link-person')).toHaveCount(people.length);
      await expect(id(page, 'link-submit')).toContainText('已经对应了别的账号');
      await fits(page, review(page));
      if (phone) {
        await easy(id(page, 'link-submit'));
        await narrow(page);
      }
      await shot(page, `${name}-02-找员工`);

      // 缺内容时说明，不前进。
      await id(page, 'link-next').click();
      await expect(id(page, 'link-problem')).toContainText('选择一名员工');
      await expect(id(page, 'link-problem')).toBeInViewport({ ratio: 1 });
      await id(page, 'link-person').first().locator('label').click();
      await id(page, 'link-reason').fill('入职开通');
      await id(page, 'link-next').scrollIntoViewIfNeeded();
      await shot(page, `${name}-03-写原因`);
      await id(page, 'link-next').click();
      await expect(id(page, 'link-check')).toContainText(
        '现在登录和权限都不变',
      );
      await fits(page, review(page));
      await shot(page, `${name}-04-核对后提交`);

      // 提交后到清单，自己提交的只能撤回。
      await id(page, 'link-send').click();
      await expect(id(page, 'link-done')).toBeVisible();
      await shot(page, `${name}-05-已提交`);
      expect(backend.sent('submit')).toHaveLength(1);
      await id(page, 'link-view').click();
      await expect(id(page, 'link-row')).toHaveCount(1);
      await expect(id(page, 'link-approve')).toHaveCount(0);
      await expect(id(page, 'link-return')).toHaveCount(0);
      await fits(page, review(page));
      await shot(page, `${name}-06-自己提交的`);
      await id(page, 'link-withdraw').click();
      await id(page, 'link-confirm').click();
      await expect(id(page, 'links-empty')).toBeVisible();
      await clean(page, backend);
    });

    test('核对：首次通过，换人先勾选再通过，退回写原因', async ({ page }) => {
      const backend = await start(page, [
        request('1'),
        request('2', rebind),
        request('3'),
      ]);
      await expect(id(page, 'links-open')).toContainText('3');
      await shot(page, `${name}-07-入口`);
      await open(page);
      await fits(page, review(page));
      if (phone) {
        await easy(review(page));
        await narrow(page);
      }
      await shot(page, `${name}-08-待核清单`);

      // 第一份名字相同，直接通过。
      await id(page, 'link-approve').first().click();
      await expect(id(page, 'link-accept')).toHaveCount(0);
      await id(page, 'link-confirm').click();
      await expect(id(page, 'link-row')).toHaveCount(2);

      // 第二份是换人，名字不同，不勾选不能通过。
      await id(page, 'link-approve').first().click();
      await id(page, 'link-confirm').click();
      await expect(id(page, 'link-problem')).toContainText('先勾选');
      await expect(id(page, 'link-problem')).toBeInViewport({ ratio: 1 });
      expect(backend.sent('approve')).toHaveLength(1);
      await fits(page, review(page));
      await shot(page, `${name}-09-姓名不同`);
      await review(page).locator('.link-accept').click();
      await id(page, 'link-confirm').click();
      await expect(id(page, 'link-row')).toHaveCount(1);
      expect(backend.sent('approve')[1]).toEqual({
        acceptNameDifference: true,
        id: '2',
        revision: 'rev-sample-2',
      });

      // 第三份退回，必须写原因。
      await id(page, 'link-return').click();
      await id(page, 'link-confirm').click();
      await expect(id(page, 'link-problem')).toContainText('1 至 500 字');
      await id(page, 'link-return-reason').fill('选错了人');
      await shot(page, `${name}-10-退回`);
      await id(page, 'link-confirm').click();
      await expect(id(page, 'links-empty')).toBeVisible();

      // 已处理里有结果，没有办理按钮。
      await review(page).getByRole('button', { name: '已处理' }).click();
      await expect(id(page, 'link-row')).toHaveCount(3);
      await expect(id(page, 'link-approve')).toHaveCount(0);
      await expect(review(page)).toContainText('选错了人');
      await fits(page, review(page));
      await shot(page, `${name}-11-已处理`);
      await clean(page, backend);
    });

    test('换人：没有收到结果时按原申请重试，离开先问', async ({ page }) => {
      const backend = await start(page);
      const submit = backend.routes['enterprise-users/links/submit'];
      await enter(page, 1);
      await id(page, 'link-query').fill('HC003');
      await id(page, 'link-query').press('Enter');
      await expect(id(page, 'link-person')).toHaveCount(1);
      await id(page, 'link-person').locator('label').click();
      await id(page, 'link-reason').fill('入职开通');

      // 有没保存的内容，按 Esc 先问，继续填写时内容还在。
      await page.keyboard.press('Escape');
      await expect(id(page, 'drawer-discard')).toBeVisible();
      await covered(page);
      await fits(page, review(page));
      await shot(page, `${name}-12-离开先问`);
      await id(page, 'drawer-continue').click();
      await expect(id(page, 'link-reason')).toHaveValue('入职开通');
      await id(page, 'link-next').click();
      await expect(id(page, 'link-check')).toContainText('姓名不同');
      await id(page, 'link-check')
        .getByText('核对通过后')
        .scrollIntoViewIfNeeded();
      await shot(page, `${name}-13-换人核对`);

      // 服务器存下了，但回复没有送到。
      backend.routes['enterprise-users/links/submit'] = (call) => {
        submit?.(call);
        return { body: { code: 502 }, status: 502 };
      };
      await id(page, 'link-send').click();
      await expect(id(page, 'link-issue')).toContainText('不会变成两份');
      await expect(id(page, 'link-back')).toBeDisabled();
      await shot(page, `${name}-14-按原申请重试`);
      backend.routes['enterprise-users/links/submit'] = submit ?? (() => ({}));
      await id(page, 'link-send').click();
      await expect(id(page, 'link-done')).toBeVisible();
      const [first, second] = backend.sent('submit');
      expect(second).toEqual(first);
      expect(backend.links).toHaveLength(1);
      await clean(page, backend);
    });
  });
}

/** 一直按 Tab，直到焦点落在要找的按钮上。 */
async function reach(page: Page, name: string) {
  for (let step = 0; step < 30; step++) {
    await page.keyboard.press('Tab');
    const now = await page.evaluate(
      () => (document.activeElement as HTMLElement | null)?.dataset.testid,
    );
    if (now === name) return;
  }
  throw new Error(`按 Tab 到不了 ${name}`);
}

test('只用键盘：打开清单、通过、关闭，焦点回到入口', async ({ page }) => {
  const backend = await start(page, [request('1')]);
  await id(page, 'links-open').focus();
  await page.keyboard.press('Enter');
  await expect(id(page, 'link-row')).toBeVisible();
  // 一路只按键，不点鼠标。
  await reach(page, 'link-approve');
  await page.keyboard.press('Enter');
  await reach(page, 'link-confirm');
  await page.keyboard.press('Enter');
  await expect(id(page, 'links-empty')).toBeVisible();
  expect(backend.sent('approve')).toHaveLength(1);
  // 没有没保存的内容，直接关闭。
  await page.keyboard.press('Escape');
  await expect(id(page, 'links-drawer')).toHaveCount(0);
  await expect(id(page, 'links-open')).toBeFocused();
});
