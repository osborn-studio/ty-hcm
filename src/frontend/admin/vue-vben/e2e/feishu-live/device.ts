// 一台设备的浏览器环境。接口全部走真实后端，只有飞书脚本和授权页由本机提供。
import type {
  Browser,
  BrowserContext,
  Page,
  Request,
  Response,
  Route,
} from '@playwright/test';

import type { Feishu, Person } from './feishu';

import { expect } from '@playwright/test';

import { origin } from './backend';
import { appId, authorizeUrl } from './feishu';

const sdk = 'https://sdk.example.test/h5-js-sdk-1.0.0.js'; // 与构建时的虚构地址一致
const prefix = '/admin/v1/';
// 两种宽度对应的系统。
const system = {
  desktop: 'Macintosh; Intel Mac OS X 10_15_7',
  mobile: 'Linux; Android 14',
};

/** 在飞书里打开时的浏览器标识。真实标识要在真机上核实。 */
const inside = (size: keyof typeof system) =>
  `Mozilla/5.0 (${system[size]}) AppleWebKit/537.36 Chrome/120.0 Safari/537.36 Lark/7.2.0`;

// 飞书脚本替身。登录码由本机模拟飞书发出，界面和参数不在这里核对。
const script = `window.h5sdk={ready:(f)=>f()};window.tt={requestAccess:(o)=>
  window.feishuCode(o.appID,o.scopeList).then((code)=>code?o.success({code}):o.fail({errno:1}))};`;

// 桌面宽度和手机宽度。
export const sizes = {
  desktop: { height: 800, width: 1366 },
  mobile: { height: 812, width: 375 },
};
export type Size = keyof typeof sizes;

// 一部手机：飞书客户端的浏览器标识和屏幕大小，按触屏操作。
export interface Phone {
  agent: string;
  viewport: { height: number; width: number };
}

/** 新设备的浏览器参数。给了手机就按那部手机来。 */
function screen(size: Size, client?: boolean, phone?: Phone) {
  const { agent, viewport } = phone ?? { viewport: sizes[size] };
  const inner = agent ?? (client ? inside(size) : undefined);
  return {
    ...(inner ? { userAgent: inner } : {}),
    ...(phone ? { hasTouch: true, isMobile: true } : {}),
    viewport,
  };
}

// 一次接口往来。正文只在内存里，报错时不输出。
export interface Exchange {
  body: Record<string, any>; // 应答正文
  path: string;
  sent: Record<string, any>; // 请求正文
  status: number;
  token: string; // 请求带的令牌
}

/** 读出应答。没有正文时按空对象处理。 */
async function exchange(response: Response): Promise<Exchange> {
  const request = response.request();
  const text = await response.text().catch(() => '');
  const json = response.headers()['content-type']?.includes('json');
  const { authorization = '' } = request.headers();
  return {
    body: json && text ? JSON.parse(text) : {},
    path: new URL(response.url()).pathname.slice(prefix.length),
    sent: request.postDataJSON() ?? {},
    status: response.status(),
    token: authorization.replace('Bearer ', ''),
  };
}

// 每个浏览器环境里还没有结果的接口请求。
const waiting = new WeakMap<BrowserContext, Set<Request>>();

/** 是不是本系统的接口。 */
function isCall(address: string) {
  const url = new URL(address);
  return url.origin === origin && url.pathname.startsWith(prefix);
}

/** 记下发出去、还没有结果的接口请求。 */
function watchCalls(context: BrowserContext) {
  const pending = new Set<Request>();
  waiting.set(context, pending);
  context.on('request', (request) => {
    if (isCall(request.url())) pending.add(request);
  });
  context.on('requestfinished', (request) => pending.delete(request));
  context.on('requestfailed', (request) => pending.delete(request));
}

/** 等接口都有了结果，并且半秒内没有再发新的。 */
export async function answered(page: Page) {
  const pending = waiting.get(page.context());
  let quiet = 0; // 连续几次看都没有在等的
  const look = () => (quiet = pending?.size ? 0 : quiet + 1);
  await expect
    .poll(look, { intervals: [100], message: '接口没有回完', timeout: 30_000 })
    .toBeGreaterThan(5);
}

/** 一台设备。多个标签页共用登录状态。 */
export class Device {
  private feishu: Feishu;
  private reading: Promise<Exchange>[] = [];
  addresses: string[] = []; // 地址栏出现过的全部地址
  context: BrowserContext;
  external: string[] = []; // 本机以外的请求，正常应为空
  faults: string[] = []; // 页面里没有处理的报错，正常应为空
  hold = false; // 在授权页停下，等本人点同意
  logs: string[] = []; // 浏览器日志
  person?: Person; // 飞书里当前登录的人，空值表示没有放行
  scripts = 0; // 飞书脚本加载次数

  private constructor(context: BrowserContext, feishu: Feishu) {
    this.context = context;
    this.feishu = feishu;
  }

  /** 开一台新设备。在飞书里打开时换成飞书的浏览器标识。 */
  static async open(
    browser: Browser,
    feishu: Feishu,
    options: { client?: boolean; person?: Person; phone?: Phone; size: Size },
  ) {
    const { client, person, phone, size } = options;
    const context = await browser.newContext({
      locale: 'zh-CN',
      serviceWorkers: 'block',
      timezoneId: 'Asia/Shanghai',
      ...screen(size, client, phone),
    });
    // 先接管请求再打开页面，第一个请求也不会漏掉。
    const device = new Device(context, feishu);
    device.person = person;
    await device.attach();
    return device;
  }

  /** 本机页面放行，授权页和飞书脚本由本机提供，其他地址记下来并拦住。 */
  private async answer(route: Route) {
    const url = new URL(route.request().url());
    if (url.origin === origin || /^(?:blob|data):$/.test(url.protocol))
      return route.continue();
    if (url.href === sdk) {
      this.scripts += 1;
      return route.fulfill({ body: script, contentType: 'text/javascript' });
    }
    if (url.origin + url.pathname === authorizeUrl)
      return this.authorize(route);
    this.external.push(url.origin);
    return route.abort();
  }

  /** 接管请求，并记录地址、日志和接口往来。 */
  private async attach() {
    const { context } = this;
    await context.exposeFunction('feishuCode', (id: string, scopes: string[]) =>
      this.code(id, scopes),
    );
    await context.route('**/*', (route) => this.answer(route));
    context.on('console', (item) => this.logs.push(item.text()));
    context.on('weberror', (item) => this.faults.push(item.error().message));
    watchCalls(context);
    context.on('response', (response) => {
      if (isCall(response.url())) this.reading.push(exchange(response));
    });
    // 地址栏变化包括站内跳转。
    context.on('page', (page) =>
      page.on('framenavigated', (frame) => this.addresses.push(frame.url())),
    );
  }

  /** 授权页替身：本人点同意后带着登录码回来，点拒绝时带着 error 回来。 */
  private authorize(route: Route) {
    const url = route.request().url();
    const query = new URL(url).searchParams;
    const back = new URL(query.get('redirect_uri') ?? origin);
    back.searchParams.set('error', 'access_denied');
    back.searchParams.set('state', query.get('state') ?? '');
    const target = this.person
      ? this.feishu.authorize(url, this.person)
      : back.href;
    if (!this.hold)
      return route.fulfill({ headers: { location: target }, status: 302 });
    // 停在授权页，等用例点同意。
    const safe = target.replaceAll('&', '&amp;');
    return route.fulfill({
      body: `<a href="${safe}">同意</a>`,
      contentType: 'text/html; charset=utf-8',
    });
  }

  /** 飞书客户端发码。参数不对时与真实客户端一样走失败。 */
  private code(id: string, scopes: string[]) {
    const wrong = id !== appId || scopes.length > 0;
    return wrong || !this.person ? '' : this.feishu.issue(this.person);
  }

  /** 带着指定令牌直接调接口，有正文用 POST。不带令牌时传空字符串。 */
  async call(token: string, path: string, data?: object) {
    const response = await this.context.request.fetch(
      `${origin}${prefix}${path}`,
      {
        data,
        headers: token ? { Authorization: `Bearer ${token}` } : {},
        maxRedirects: 0,
        method: data ? 'POST' : 'GET',
      },
    );
    const body = await response.json().catch(() => ({}));
    return { body, status: response.status() };
  }

  /** 到目前为止的全部接口往来，可以只看一个接口。 */
  async exchanges(path?: string) {
    const all = await Promise.all(this.reading);
    return path ? all.filter((item) => item.path === path) : all;
  }

  /** 服务器发给这台设备的全部令牌。 */
  async issued() {
    const all = await this.exchanges();
    return all
      .flatMap(({ body }) => [body, body.tokens ?? {}])
      .flatMap((body) => [body.access_token, body.refresh_token])
      .filter(Boolean);
  }

  /** 新标签页。 */
  page() {
    return this.context.newPage();
  }

  /** 最近一次发出的访问令牌。 */
  async token() {
    const all = await this.exchanges();
    const found = all.map(
      ({ body }) => body.access_token ?? body.tokens?.access_token,
    );
    return String(found.findLast(Boolean) ?? '');
  }
}

/** 没有横向滚动，输入框和按钮都完整落在屏幕宽度里。表格自己会滚动，可以只看一块。 */
export async function fits(page: Page, within = 'body') {
  await settled(page);
  const bad = await page.evaluate((root) => {
    const width = document.documentElement.clientWidth;
    const wide = document.documentElement.scrollWidth > width;
    // 收起来的面板宽度是 0，里面的按钮本来就看不到。
    const folded = (item: Element | null): boolean =>
      !!item && (item.clientWidth === 0 || folded(item.parentElement));
    const parts = ['input', 'button', 'textarea'].map(
      (tag) => `${root} ${tag}`,
    );
    // 看得见、但左右超出屏幕的控件。
    const cut = [...document.querySelectorAll(parts.join(','))]
      .filter((item) => !folded(item.parentElement))
      .map((item) => ({ box: item.getBoundingClientRect(), item }))
      .filter(({ box }) => box.width > 0 && box.height > 0)
      .filter(({ box }) => box.left < 0 || box.right > width + 0.5)
      .map(({ item }) => item.outerHTML.slice(0, 80));
    return wide ? ['横向滚动', ...cut] : cut;
  }, within);
  expect(bad).toEqual([]);
}

/** 等进场动画结束。一直转的加载图标没有结束时间，不等它。 */
export async function settled(page: Page) {
  await page.waitForFunction(() =>
    document.getAnimations().every((item) => {
      const end = item.effect?.getComputedTiming().endTime;
      return end === Infinity || item.playState !== 'running';
    }),
  );
}
