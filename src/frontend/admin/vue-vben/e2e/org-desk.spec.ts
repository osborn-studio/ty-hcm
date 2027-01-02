// 组织待办的浏览器检查：两样都管的人从今日看到提示、进新入口、打开单据、同意；没有权限的人直接输网址。
// 后端是替身，不访问任何外部地址。先在本机起前端，变量和飞书检查相同。
import type { BrowserContext, Page, Route } from '@playwright/test';

import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

const origin = process.env.ORG_DESK_WEB ?? 'http://127.0.0.1:5796';
const sizes = {
  desktop: { height: 800, width: 1366 },
  phone: { height: 844, width: 390 },
};
test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
});
test.setTimeout(90_000);

/** 按服务器下发的格式造一页菜单。 */
const entry = (name: string, path: string, title: string) => ({
  component: `${path}/index`,
  meta: { title },
  name,
  path,
});
const bench = '/app/workbench'; // 工作台
const orgDesk = '/app/opm/org_desk'; // 组织待办
/** 人事待办的三页。 */
const split = {
  ...entry('WorkspaceHome', bench, '工作台'),
  component: '',
  redirect: `${bench}/pending`,
  children: [
    entry('PersonnelPending', `${bench}/pending`, '我的待办'),
    entry('PersonnelMine', `${bench}/mine`, '我发起的'),
    entry('PersonnelHandled', `${bench}/handled`, '我已办理'),
  ],
};
const books = entry('EnterpriseBooks', '/app/books', '账套管理');
const orgPages = [
  entry('OrgUnitManagement', '/app/opm/org_unit', '组织管理'),
  entry('PositionManagement', '/app/opm/position', '岗位管理'),
  entry('OrganizationDesk', orgDesk, '组织待办'),
];
/** 经办 HR 的三类单据和员工清单。 */
const relations = {
  meta: { title: '员工关系' },
  name: 'PersonnelRelations',
  path: '/app/relations',
  redirect: '/app/personnel',
  children: [
    entry('PersonnelRoster', '/app/personnel', '花名册'),
    entry('PersonnelEntry', '/app/personnel/entry', '员工入职'),
    entry('PersonnelMove', '/app/personnel/move', '员工异动'),
  ],
};
type Menu = { name: string; path: string } & Partial<typeof relations>;
/** 包成服务器给的一棵菜单。 */
const menu = (children: Menu[]) => ({
  component: 'BasicLayout',
  meta: { title: '组织与权限' },
  name: 'Directory',
  path: '/app',
  redirect: children[0]?.path,
  children,
});

/** 等审批的虚构组织变更。 */
const ticket = {
  actions: ['APPROVE', 'RETURN'],
  business: 'CREATE',
  caseId: '71',
  effectiveOn: '2027-01-10',
  generation: 1,
  pending: true,
  revision: 1,
  state: 'PENDING',
  title: '虚构江边店',
  updatedAt: '2027-01-02T01:00:00Z',
  version: '3',
};
/** 一件人事单据，用来看两种待办不混在一起。 */
const personnel = {
  actions: ['APPROVE', 'RETURN'],
  caseId: '18',
  effectiveOn: '2027-01-05',
  employeeName: '虚构乙',
  kind: 'ENTRY',
  positionName: '店员',
  requiredAction: '审批',
  storeName: '虚构一店',
  title: '员工入职',
};

/** 模拟后端。 */
class Backend {
  calls: string[] = []; // 前端发出的接口请求
  done = false; // 组织变更是否已经同意
  external: string[] = []; // 本机以外的请求，正常应为空
  menus: Menu[] = []; // 下发的菜单
  sent: Record<string, unknown>[] = []; // 办理请求的正文

  /** 本机页面放行，接口用替身，其他地址一律拦下。 */
  private answer(route: Route) {
    const url = new URL(route.request().url());
    if (url.origin !== origin && !/^(?:blob|data):$/u.test(url.protocol)) {
      this.external.push(url.origin);
      return route.abort();
    }
    const path = url.pathname.split('/admin/v1/')[1];
    if (!path) return route.continue();
    this.calls.push(path);
    const body = route.request().postDataJSON() ?? {};
    return route.fulfill({ json: this.reply(path, url, body) });
  }

  /** 记下办理请求，同意以后换成已批准。 */
  private change(body: Record<string, unknown>) {
    this.sent.push(body);
    this.done = true;
    return { caseId: '71', execution: 'READY', revision: 1, state: 'APPROVED' };
  }

  /** 组织变更的清单，办完就不在待办里。 */
  private desk(tab: null | string) {
    const row = this.done
      ? { ...ticket, actions: [], pending: false, state: 'APPROVED' }
      : ticket;
    const shown = this.done ? tab !== 'pending' : tab !== 'handled';
    return {
      bookId: '8',
      forms: [],
      handled: this.done ? '1' : '0',
      pending: this.done ? '0' : '1',
      snapshot: 's-1',
      total: shown ? '1' : '0',
      zone: 'Asia/Shanghai',
      items: shown ? [row] : [],
    };
  }

  /** 单据详情，办完就没有可做的动作。 */
  private detail() {
    const item = this.done
      ? { ...ticket, actions: [], state: 'APPROVED' }
      : ticket;
    return {
      form: {
        business: 'CREATE',
        organization: {
          brand: 'a',
          code: 'A09',
          kind: 'STORE',
          name: ticket.title,
          parentId: 2,
          reason: '虚构开业',
        },
      },
      item,
      reviewers: ['虚构审批人'],
    };
  }

  /** 每个接口的回复，没有设定的返回空清单。 */
  private reply(path: string, url: URL, body: Record<string, unknown>) {
    const replies: Record<string, () => object> = {
      books: () => ({
        selectedId: '8',
        items: [{ id: '8', name: '虚构账套' }],
      }),
      'enterprise-access/mine': () => ({ cases: [], total: '0' }),
      'enterprise-personnel/approvals/desk': () => ({
        total: body.tab === 'pending' ? '1' : '0',
        zone: 'Asia/Shanghai',
        items: body.tab === 'pending' ? [personnel] : [],
      }),
      'enterprise-workflow/change': () => this.change(body),
      'enterprise-workflow/desk': () => this.desk(url.searchParams.get('tab')),
      'enterprise-workflow/detail': () => this.detail(),
      'enterprise-workflow/preview': () => ({
        proof: 'proof-1',
        reviewers: ['虚构审批人'],
        target: ticket.title,
      }),
      'hcm/my-scopes': () => ({
        context: {
          bookId: '8',
          evaluatedAt: new Date().toISOString(),
          timeZone: 'Asia/Shanghai',
        },
        total: '0',
        items: [],
      }),
      login: () => ({
        access_token: 'token-a',
        expires_in: '900',
        refresh_expires_in: '86400',
        refresh_token: 'renew-a',
      }),
      me: () => ({
        homePath: bench,
        id: 7,
        realname: '虚构店长',
        username: 'sample',
      }),
      'perm-codes': () => ({ codes: ['hcm:books:enabled'] }),
      routes: () => ({ items: [menu(this.menus)] }),
    };
    return replies[path]?.() ?? { items: [] };
  }

  /** 接管全部请求。 */
  async attach(context: BrowserContext) {
    await context.route('**/*', (route) => this.answer(route));
  }
}

/** 用虚构账号登录，等外框出来。 */
async function signIn(page: Page, menus: Menu[]) {
  const backend = new Backend();
  backend.menus = menus;
  await backend.attach(page.context());
  await page.goto(origin);
  await page.locator('input').first().fill('sample');
  await page.locator('input[type=password]').fill('typed-pw');
  await page.locator('input[type=password]').press('Enter');
  await expect(page.locator('.shell-top')).toBeVisible();
  return backend;
}

/** 截图留给人看。等提示消失、动画结束。 */
async function shot(page: Page, name: string) {
  await page
    .getByText('登录成功', { exact: true })
    .waitFor({ state: 'hidden' });
  await page.waitForTimeout(600);
  const folder = process.env.ORG_DESK_SHOTS;
  if (folder) await page.screenshot({ path: join(folder, `${name}.png`) });
}

/** 没有横向滚动。 */
async function fits(page: Page) {
  const wide = await page.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth,
  );
  expect(wide).toBe(0);
}

for (const [name, viewport] of Object.entries(sizes)) {
  test.describe(`宽度 ${name}`, () => {
    test.use({ viewport });

    test('两样都管的人：今日提示、进组织待办、打开单据、同意', async ({
      page,
    }) => {
      const backend = await signIn(page, [...orgPages, split, books]);
      // 今日先说人事的件数，组织变更另写一行。
      await expect(page.locator('h1')).toContainText('1 件事等你');
      const hint = page.getByTestId('today-org');
      await expect(hint).toHaveText('有 1 件组织变更等你处理，去组织待办');
      await fits(page);
      await shot(page, `${name}-01-今日提示`);

      await hint.click();
      await expect(page).toHaveURL(`${origin}/#${orgDesk}`);
      await expect(page.locator('h1')).toHaveText('1 件组织变更等你处理');
      await expect(page.getByTestId('work-tab-mine')).toBeVisible();
      await fits(page);
      await shot(page, `${name}-02-组织待办`);

      // 打开那张单，只有一张，内容就是组织变更。
      await page.getByTestId('work-open-71').click();
      await expect(page.getByTestId('work-detail')).toContainText('虚构开业');
      await page.getByTestId('work-APPROVE').scrollIntoViewIfNeeded();
      await fits(page);
      await shot(page, `${name}-03-打开单据`);
      await page.getByTestId('work-APPROVE').click();
      await page.getByTestId('work-confirm').click();
      await expect(page.getByTestId('work-result')).toContainText('#71');
      expect(backend.sent).toHaveLength(1);
      expect(backend.sent[0]).toMatchObject({
        action: 'APPROVE',
        caseId: '71',
        proof: 'proof-1',
      });
      await page.getByTestId('work-result').scrollIntoViewIfNeeded();
      await fits(page);
      await shot(page, `${name}-04-同意以后`);

      // 办完以后今日不再提。
      await page.goto(`${origin}/#/app/today`);
      await expect(page.locator('h1')).toContainText('1 件事等你');
      await expect(hint).toHaveCount(0);
      await shot(page, `${name}-05-办完后的今日`);
      expect(backend.external).toEqual([]);
    });

    test('带单据号的链接直接打开那张单，地址里不留号', async ({ page }) => {
      const backend = await signIn(page, [...orgPages, split, books]);
      await page.goto(`${origin}/#${orgDesk}?caseId=71`);
      await expect(page.getByTestId('work-detail')).toContainText('虚构开业');
      await expect(page).toHaveURL(`${origin}/#${orgDesk}`);
      await page.getByTestId('work-close').click();
      await expect(page.getByTestId('work-open-71')).toBeVisible();
      await page.reload();
      await expect(page.getByTestId('work-open-71')).toBeVisible();
      await expect(page.getByTestId('work-detail')).toHaveCount(0);
      expect(backend.external).toEqual([]);
    });

    test('入口放不下时组织待办在更多里，底栏最多五项', async ({ page }) => {
      await signIn(page, [...orgPages, split, relations, books]);
      await expect(page.locator('h1')).toBeVisible();
      await page.goto(`${origin}/#/app/more`);
      const link = page.locator('.os-page').getByText('组织待办');
      await expect(link).toBeVisible();
      const items = page.locator('.shell-nav a:visible');
      expect(await items.count()).toBeLessThanOrEqual(5);
      await fits(page);
      await shot(page, `${name}-06-更多`);
      await link.click();
      await expect(page).toHaveURL(`${origin}/#${orgDesk}`);
      await expect(page.locator('h1')).toHaveText('1 件组织变更等你处理');
    });

    test('有人事待办的人从更多看自己的授权范围', async ({ page }) => {
      const backend = await signIn(page, [split, relations, books]);
      await expect(page.locator('h1')).toBeVisible();
      await page.goto(`${origin}/#/app/more`);
      await page.locator('.os-page').getByText('我的授权范围').click();
      await expect(page).toHaveURL(`${origin}/#/app/my-scopes`);
      await expect(page.locator('h1')).toHaveText('我的授权范围');
      await expect(page.getByText('当前有效范围 0 条')).toBeVisible();
      await fits(page);
      await shot(page, `${name}-08-授权范围`);
      expect(backend.external).toEqual([]);
    });

    test('没有权限的人看不到，输网址和陌生网址一样', async ({ page }) => {
      const backend = await signIn(page, [split, books]);
      await expect(page.locator('h1')).toContainText('1 件事等你');
      await expect(page.getByTestId('today-org')).toHaveCount(0);
      const seen: string[] = [];
      for (const path of [
        orgDesk,
        `${orgDesk}?caseId=71`,
        '/app/opm/no_such_page',
      ]) {
        await page.goto(`${origin}/#${path}`);
        await expect(page.getByText('组织待办')).toHaveCount(0);
        await page.waitForTimeout(600);
        seen.push(await page.locator('body').innerText());
      }
      expect(new Set(seen).size).toBe(1);
      await shot(page, `${name}-07-没有权限`);
      // 没有入口就一次也不问。
      expect(
        backend.calls.filter((path) => path.startsWith('enterprise-workflow')),
      ).toEqual([]);
    });
  });
}
