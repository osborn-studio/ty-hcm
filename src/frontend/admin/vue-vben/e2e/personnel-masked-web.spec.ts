// 证件号码、银行卡号和工资默认遮住的页面检查。后端全是替身，资料都是虚构的，不访问外部地址。
// 先在本机起前端，VITE_AES_KEY 用随机值，再用 MASK_WEB 指定地址。
import type { BrowserContext, Locator, Page, Route } from '@playwright/test';

import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { localChrome } from './org01-isolation';
import { covered, reveal } from './personnel/masked';

const origin = process.env.MASK_WEB ?? 'http://127.0.0.1:5740';
const sizes = {
  desktop: { height: 1000, width: 1440 },
  mobile: { height: 844, width: 390 },
};
test.use({
  channel: 'chrome',
  launchOptions: localChrome,
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
});
test.setTimeout(90_000);

// 每份工作的三项完整内容，只由「查看」接口返回。
const full: Record<string, Record<string, string>> = {
  'job-1': {
    'bank.number': '000012345678',
    'identity.number': '99000020000229001X',
    salary: '6300.00',
  },
  // 同一个人在另一家公司的工作，只有工资不同。
  'job-1b': {
    'bank.number': '000012345678',
    'identity.number': '99000020000229001X',
    salary: '7100.00',
  },
  'job-2': {
    'bank.number': '000012340002',
    'identity.number': '990000200002290028',
    salary: '4275.00',
  },
};
const secret = /99000020000229|0000123\d{5}|6,?300|7,?100|4,?275/; // 任何一项完整内容
const labels = ['证件号码', '银行卡号', '工资金额'] as const;
const people: Record<string, string> = {
  'job-1': '示例甲',
  'job-1b': '示例甲',
  'job-2': '示例乙',
  'job-3': '示例丙',
};

// 服务器下发的花名册菜单。
const menu = {
  component: 'BasicLayout',
  meta: { title: '员工关系' },
  name: 'Relations',
  path: '/app/relations',
  children: [
    {
      component: '/app/personnel/index',
      meta: { title: '花名册' },
      name: 'PersonnelRoster',
      path: '/app/personnel',
    },
  ],
};

// 名册一行的公共部分。
function job(key: string) {
  return {
    actions: ['DETAIL'],
    fields: {
      'bank.name': '示例银行',
      company: 'c1',
      name: people[key],
      position: 'p1',
      staffNo: { 'job-2': '0002', 'job-3': '0003' }[key] ?? '0001',
      status: 'REGULAR',
    },
    key,
    names: { company: '示例公司', position: '示例岗位' },
  };
}

// 详情只带遮住后的一组，示例甲同时在两家公司任职。示例丙的这三项没有权限，整组都不返回。
function detail(key: string) {
  if (key === 'job-3') return job(key);
  const own = full[key] ?? {};
  const masked = {
    'bank.number': own['bank.number']?.slice(-4),
    'identity.number': own['identity.number']?.slice(-4),
    salary: '',
  };
  const companies = { 'job-1': '示例甲公司', 'job-1b': '示例乙公司' };
  return {
    ...job(key),
    companies: key === 'job-2' ? undefined : companies,
    currency: 'CNY',
    masked,
    salaryUnit: 'MONTH',
  };
}

interface Call {
  body: { accessOnly?: boolean; item?: string; key?: string } & {
    target?: { key?: string };
  };
  path: string;
}

/** 模拟后端。用例只改权限版本和「查看」的结果。 */
class Backend {
  calls: Call[] = []; // 前端发出的接口请求
  external: string[] = []; // 本机以外的请求，正常应为空
  replies: string[] = []; // 除「查看」以外的全部返回
  status = 200; // 「查看」接口的状态码
  version = 'v1'; // 当前权限版本

  /** 本机页面放行，接口用替身，其他地址一律拦下。 */
  private answer(route: Route) {
    const url = new URL(route.request().url());
    if (url.origin !== origin && !/^(?:blob|data):$/.test(url.protocol)) {
      this.external.push(url.origin);
      return route.abort();
    }
    const path = url.pathname.split('/admin/v1/')[1];
    if (!path) return route.continue();
    const call = { body: route.request().postDataJSON() ?? {}, path };
    this.calls.push(call);
    const shown = path.endsWith('personnel-daily/reveal');
    const json = shown ? this.reveal(call) : this.reply(call);
    if (!shown) this.replies.push(JSON.stringify(json));
    return route.fulfill({ json, status: shown ? this.status : 200 });
  }

  /** 名册和登录后的公共接口，没有列出的返回空。 */
  private reply({ body, path }: Call): object {
    const snapshot = 'snapshot-1';
    const end = new Date(Date.now() + 3_600_000).toISOString();
    const replies: Record<string, () => object> = {
      'enterprise-personnel/capabilities': () => ({
        items: [{ action: 'handle', objectId: 'a', until: end }],
      }),
      'enterprise-personnel-daily/detail': () =>
        body.accessOnly
          ? { accessVersion: this.version }
          : {
              accessVersion: this.version,
              snapshot,
              items: [detail(body.key ?? '')],
            },
      'enterprise-personnel-daily/list': () => ({
        day: '2027-01-02',
        snapshot,
        total: 3,
        items: [job('job-1'), job('job-2'), job('job-3')],
      }),
      login: () => ({
        access_token: 'token-a',
        expires_in: '900',
        refresh_expires_in: '86400',
        refresh_token: 'renew-a',
      }),
      me: () => ({
        homePath: '/app/personnel',
        id: 1,
        realname: '示例经办',
        username: 'sample',
      }),
      'perm-codes': () => ({ codes: ['hcm:books:enabled'] }),
      routes: () => ({ items: [menu] }),
    };
    return replies[path]?.() ?? { items: [] };
  }

  /** 一次只给一项，状态码不是 200 时没有内容。 */
  private reveal({ body }: Call) {
    if (this.status !== 200) return { code: this.status, message: '原文' };
    const value = full[body.target?.key ?? '']?.[body.item ?? ''];
    return { item: body.item, value };
  }

  /** 接管全部请求。 */
  async attach(context: BrowserContext) {
    await context.route('**/*', (route) => this.answer(route));
  }

  /** 「查看」请求的次数。 */
  views() {
    return this.calls.filter((call) => call.path.endsWith('/reveal')).length;
  }
}

/** 登录后停在花名册。 */
async function start(page: Page) {
  const backend = new Backend();
  await backend.attach(page.context());
  await page.goto(`${origin}/#/auth/login`);
  await page.locator('input').first().fill('sample');
  await page.locator('input[type=password]').fill('typed-pw');
  await page.locator('input[type=password]').press('Enter');
  await expect(page.getByRole('button', { name: '示例甲' })).toBeVisible({
    timeout: 60_000,
  });
  // 登录提示会盖住详情，先等它自己收起。
  await expect(page.getByText('登录成功')).toHaveCount(0, { timeout: 15_000 });
  return backend;
}

/** 打开一位员工的详情，等三项都以遮住的样子出现。 */
async function open(page: Page, name: string) {
  await page.getByRole('button', { name }).first().click();
  const drawer = page.getByRole('dialog').last();
  for (const label of labels) await covered(drawer, label);
  return drawer;
}

/** 抽屉里找不到任何一项完整内容，失败时不带出内容。 */
async function hidden(drawer: Locator) {
  for (const label of labels) await covered(drawer, label);
  expect(secret.test(await drawer.innerText())).toBe(false);
}

/** 抽屉从右侧滑入，等动画结束再量位置。一直转的加载图标没有结束时间，不等。 */
async function settled(page: Page) {
  await page.waitForFunction(() =>
    document.getAnimations().every((item) => {
      const end = item.effect?.getComputedTiming().endTime;
      return end === Infinity || item.playState !== 'running';
    }),
  );
}

/** 截图留给人看。遮住的页面没有完整内容，虚构资料也可以截。 */
async function shot(page: Page, name: string) {
  const folder = process.env.MASK_SHOTS;
  await page.waitForTimeout(600);
  if (folder) await page.screenshot({ path: join(folder, `${name}.png`) });
}

/** 模拟切走和切回。在页面里执行。 */
function away(hidden: boolean) {
  const state = hidden ? 'hidden' : 'visible';
  Object.defineProperties(document, {
    hidden: { configurable: true, get: () => hidden },
    visibilityState: { configurable: true, get: () => state },
  });
  document.dispatchEvent(new Event('visibilitychange'));
}

/** 浏览器里留下的全部内容：两种存储、网页缓存和浏览器数据库。在页面里执行。 */
async function stored() {
  const kept: unknown[] = [{ ...localStorage }, { ...sessionStorage }];
  for (const name of await caches.keys()) {
    const cache = await caches.open(name);
    const replies = await cache.matchAll();
    kept.push(name, await Promise.all(replies.map((reply) => reply.text())));
  }
  // 数据库只看名字，业务页面本来就不该建。
  const databases = await indexedDB.databases();
  kept.push(databases.map((item) => item.name));
  return JSON.stringify(kept);
}

for (const [size, viewport] of Object.entries(sizes)) {
  test.describe(`宽度 ${size}`, () => {
    test.use({ viewport });

    test('默认遮住，点了才显示，再点重新遮住', async ({ page }) => {
      const backend = await start(page);
      const drawer = await open(page, '示例甲');
      await shot(page, `${size}-01-默认遮住`);
      expect(backend.views()).toBe(0);
      expect(secret.test(backend.replies.join('\n'))).toBe(false);
      expect(await reveal(drawer, '证件号码')).toBe('99000020000229001X');
      expect(await reveal(drawer, '银行卡号')).toBe('000012345678');
      expect(await reveal(drawer, '工资金额')).toBe('6,300.00元/月');
      expect(backend.views()).toBe(3);
      await shot(page, `${size}-02-已查看`);
      // 完整内容不进地址和浏览器存储。
      const kept = await page.evaluate(stored);
      expect(secret.test(kept + page.url())).toBe(false);
      for (const label of labels)
        await drawer.getByRole('button', { name: `遮住 ${label}` }).click();
      await hidden(drawer);
      expect(backend.external).toEqual([]);
    });

    test('没有权限的整项不出现，也不提示没有权限', async ({ page }) => {
      const backend = await start(page);
      await page.getByRole('button', { name: '示例丙' }).first().click();
      const drawer = page.getByRole('dialog').last();
      await expect(drawer.getByText('工号').first()).toBeVisible();
      for (const label of labels)
        await expect(drawer.getByText(label)).toHaveCount(0);
      await expect(drawer.getByText('••••')).toHaveCount(0);
      await expect(drawer.getByText('没有权限')).toHaveCount(0);
      await expect(drawer.getByRole('button', { name: /^查看 / })).toHaveCount(
        0,
      );
      await shot(page, `${size}-04-没有权限`);
      expect(backend.views()).toBe(0);
    });

    test('切到后台再回来是遮住的', async ({ page }) => {
      await start(page);
      const drawer = await open(page, '示例甲');
      await reveal(drawer, '银行卡号');
      // 飞书里切走再回来触发同一个事件。切走时整页都不能留着号码。
      await page.evaluate(away, true);
      await expect(page.getByText('000012345678')).toHaveCount(0);
      expect(secret.test(await page.content())).toBe(false);
      await page.evaluate(away, false);
      await hidden(drawer);
    });

    test('切换公司、关页和换人后重新遮住', async ({ page }) => {
      await start(page);
      const drawer = await open(page, '示例甲');
      expect(await reveal(drawer, '工资金额')).toBe('6,300.00元/月');
      await drawer.getByRole('tab', { name: '示例乙公司' }).click();
      await hidden(drawer);
      // 再看时取的是新选公司的工资。
      expect(await reveal(drawer, '工资金额')).toBe('7,100.00元/月');
      await page.keyboard.press('Escape');
      await expect(drawer).toHaveCount(0);
      await hidden(await open(page, '示例甲'));
      await page.keyboard.press('Escape');
      await expect(page.getByRole('dialog')).toHaveCount(0);
      const other = await open(page, '示例乙');
      await hidden(other);
      expect(await reveal(other, '工资金额')).toBe('4,275.00元/月');
    });

    test('权限变化后八秒内重新遮住', async ({ page }) => {
      const backend = await start(page);
      const drawer = await open(page, '示例甲');
      await reveal(drawer, '证件号码');
      backend.version = 'v2';
      const shown = drawer.getByText('99000020000229001X');
      await expect(shown).toHaveCount(0, { timeout: 8000 });
      await hidden(drawer);
    });

    test('没有记下查看或资料已更新时写明怎么办', async ({ page }) => {
      const backend = await start(page);
      const drawer = await open(page, '示例甲');
      const view = drawer.getByRole('button', { name: '查看 银行卡号' });
      // 按钮的横向位置，以及名称比按钮低多少。
      const place = () =>
        view.evaluate((item) => {
          const name = item.closest('dd')?.parentElement?.querySelector('dt');
          const at = item.getBoundingClientRect();
          const title = name?.getBoundingClientRect();
          const lower = (title?.y ?? Number.NaN) - at.y;
          return [Math.round(at.x), Math.round(lower)];
        });
      await settled(page);
      const before = await place();
      backend.status = 503;
      await view.click();
      await expect(drawer.getByRole('alert')).toHaveText(
        '没有记下这次查看，所以没有显示。请重试。',
      );
      // 提示出现后，名称、号码和按钮还在原来的位置。
      expect(await place()).toEqual(before);
      await shot(page, `${size}-03-没有记下`);
      backend.status = 409;
      await view.click();
      await expect(drawer.getByRole('alert')).toContainText('资料已经更新');
      await hidden(drawer);
    });

    test('「查看」够大，页面不横向滚动', async ({ page }) => {
      await start(page);
      const drawer = await open(page, '示例甲');
      await settled(page);
      for (const label of labels) {
        const box = await drawer
          .getByRole('button', { name: `查看 ${label}` })
          .boundingBox();
        // 手机上不小于 44px，电脑上按一行文字的高度。
        const least = size === 'mobile' ? 44 : 20;
        expect(box?.height).toBeGreaterThanOrEqual(least);
        expect(box?.width).toBeGreaterThanOrEqual(least);
        expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(
          viewport.width,
        );
      }
      // 显示完整内容后同样不能撑宽。
      for (const label of labels) await reveal(drawer, label);
      const wide = await page.evaluate(() => {
        const { clientWidth, scrollWidth } = document.documentElement;
        const inner = [...document.querySelectorAll('[role=dialog] dl')];
        return (
          scrollWidth > clientWidth ||
          inner.some((item) => item.scrollWidth > item.clientWidth + 1)
        );
      });
      expect(wide).toBe(false);
    });
  });
}
