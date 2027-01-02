// 本机预览的登录和接口核对。只连回环地址，口令只从预览目录读取。
import type { APIResponse, Page, Request, Response } from '@playwright/test';

import type { Mark } from './sensitive';

import { readFile } from 'node:fs/promises';
import { isAbsolute, join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { localChrome } from '../org01-isolation';
import { desktop } from '../personnel/browser';
import { leaks } from './sensitive';

// 一次响应中可以核对的部分。
export interface Reply {
  body: unknown; // 已解析的正文，没有读到时为 undefined
  path: string; // 去掉前缀的接口路径
  status: number; // 状态码
}

// 一个账号的独立会话。
export interface Session {
  call: (path: string, body?: object) => Promise<Reply>; // 带本人令牌直接调接口
  page: Page; // 已登录的页面
  received: () => Promise<Reply[]>; // 页面到目前为止收到的全部业务响应
  visit: (path: string) => Promise<void>; // 改网址进入，等请求全部结束
}

// 业务接口的公共前缀。
const prefix = '/admin/v1/';

// 沿用桌面设置，并关掉回放、截图和录像，浏览器不能访问本机以外的地址。
export function guarded() {
  desktop();
  test.use({
    launchOptions: localChrome,
    screenshot: 'off',
    serviceWorkers: 'block',
    video: 'off',
  });
}

// 地址只认本机回环，目录须带人工环境的归属标记，防止误连别的服务。
export async function preview() {
  const { PER_PREVIEW_ORIGIN: origin = '', PER_PREVIEW_ROOT: root = '' } =
    process.env;
  if (!/^http:\/\/127\.0\.0\.1:\d{4,5}$/.test(origin) || !isAbsolute(root))
    throw new Error('请先启动本机预览，并指定地址和目录');
  // 归属标记由预览脚本首次启动时写入。
  const owner = await readFile(join(root, '.owner'), 'utf8');
  if (!owner.startsWith('local.ty-hcm.')) throw new Error('不是人工预览目录');
  return { origin, root };
}

// 预览目录中的单行文件，只取值，不输出。
async function line(name: string) {
  const { root } = await preview();
  const value = await readFile(join(root, name), 'utf8');
  return value.trim();
}

// 待入职专号在造数时随机生成，不能写死。
export function applicant() {
  return line('applicant');
}

// 造数时导出的卡照编号。页面和接口都不给这几个账号，只能从这里取来试探。
export async function cardPhoto(caseId: string) {
  const cards = JSON.parse(await line('cards.json')) as Record<
    string,
    { assetId: string; edition: string }
  >;
  const card = cards[caseId];
  if (!card) throw new Error('造数没有留下这张单的卡照编号');
  return { ...card, caseId };
}

// 读不到正文时留下 undefined，由调用处判失败，不当作没有泄露。
async function parse(response: APIResponse | Response): Promise<Reply> {
  const path = new URL(response.url()).pathname.slice(prefix.length);
  const text = await response.text().catch(() => undefined);
  const json = response.headers()['content-type']?.includes('json');
  const body = json && text ? JSON.parse(text) : text;
  return { body, path, status: response.status() };
}

// 只留人事、本人和菜单接口。登录和续期响应含令牌，账套资料含币种，都不收集。
function business(url: string) {
  const { pathname } = new URL(url);
  if (!pathname.startsWith(prefix)) return false;
  const path = pathname.slice(prefix.length);
  return /^(?:enterprise-personnel|hcm\/my-|my-|routes$)/.test(path);
}

// 口令只进输入框。失败时只说控件不可用，避免报错带出口令。
async function secret(page: Page) {
  const field = page.locator('input[type=password]');
  const password = await line('password');
  await field.fill(password).catch(() => {
    throw new Error('登录控件不可用');
  });
  return field;
}

// 先等登录回执，再等页面离开登录页。
async function enter(page: Page, origin: string, user: string) {
  await page.goto(`${origin}/#/auth/login`);
  await page.locator('input').first().fill(user);
  const field = await secret(page);
  const result = page.waitForResponse((r) =>
    r.url().endsWith(`${prefix}login`),
  );
  await field.press('Enter');
  const response = await result;
  expect(response.status(), '登录状态码').toBe(200);
  // 菜单和首页数据都到齐后才算登录完成。
  await page.waitForURL(/\/app\//, { timeout: 30_000 });
  await page.waitForLoadState('networkidle');
}

// 取页面自己发出的令牌，不读浏览器存储。令牌只留在内存里。
function listen(page: Page) {
  const seen: Promise<Reply>[] = [];
  const held = { token: '' };
  // 还没有结果的接口请求，以及最近一次开始或结束的时刻。
  const pending = new Set<Request>();
  const last = { at: Date.now() };
  page.on('request', (request) => {
    if (!request.url().includes(prefix)) return;
    pending.add(request);
    last.at = Date.now();
    const { authorization } = request.headers();
    if (authorization) held.token = authorization;
  });
  for (const event of ['requestfinished', 'requestfailed'] as const)
    page.on(event as 'requestfinished', (request) => {
      if (pending.delete(request)) last.at = Date.now();
    });
  // 收到就读正文，晚了会被浏览器回收。
  page.on('response', (response) => {
    if (business(response.url())) seen.push(parse(response));
  });
  // 改网址井号后的部分不会重新加载页面，等网络空闲会立刻返回。
  // 改为等接口全部有结果，并连续安静一段时间，防止数据没到就判“看不到”。
  const settle = async () => {
    last.at = Date.now();
    await expect
      .poll(() => pending.size === 0 && Date.now() - last.at > 1200, {
        intervals: [200],
        message: '页面接口一直没有结束',
        timeout: 30_000,
      })
      .toBe(true);
  };
  return { held, seen, settle };
}

// 直接调接口用登录时的令牌，不跟随跳转。有正文用 POST，没有用 GET。
function direct(page: Page, origin: string, token: string) {
  const options = { headers: { Authorization: token }, maxRedirects: 0 };
  return async (path: string, data?: object) => {
    const url = `${origin}${prefix}${path}`;
    const response = data
      ? await page.request.post(url, { ...options, data })
      : await page.request.get(url, options);
    return parse(response);
  };
}

// 登录并返回会话。每个用例用自己的页面，不共享登录状态。
export async function signIn(page: Page, user: string): Promise<Session> {
  const { origin } = await preview();
  const { held, seen, settle } = listen(page);
  await enter(page, origin, user);
  expect(held.token.length, '页面没有发出带令牌的请求').toBeGreaterThan(0);
  // 调用和改网址都绑定这一个账号的页面。
  return {
    call: direct(page, origin, held.token),
    page,
    received: () => Promise.all(seen),
    visit: async (path) => {
      await page.goto(`${origin}/#/app/${path}`);
      await settle();
    },
  };
}

// 取列表响应的行。不是列表时按空名单处理，由调用处核对条数。
export function items<T>(reply: Reply) {
  return (reply.body as { items?: T[] } | undefined)?.items ?? [];
}

// 状态码只能是列出的几种，报错只带接口路径和状态码。
export function answered(reply: Reply, allowed: number[]) {
  expect(allowed, `${reply.path} 返回 ${reply.status}`).toContain(reply.status);
}

// 已登录但无权，只认 403。找不到、冲突、参数错误、超时和服务器错误都不算拒绝。
export function refused(reply: Reply) {
  answered(reply, [403]);
}

// 一组响应都读到正文，且没有禁看的字段和样本值。
export function clean(replies: Reply[], marks: Mark[]) {
  expect(replies.length, '没有收到业务响应，不能判通过').toBeGreaterThan(0);
  const unread = replies.filter((reply) => reply.body === undefined);
  expect(unread.map((reply) => reply.path)).toEqual([]);
  // 只列接口、位置和类别，不列内容。
  const found = replies.flatMap((reply) =>
    leaks(reply.body, marks).map((text) => `${reply.path} ${text}`),
  );
  expect(found).toEqual([]);
}

// 页面可见文字也按同一套样本核对，只报类别。
export async function quiet(page: Page, marks: Mark[]) {
  const text = await page.locator('body').innerText();
  expect(leaks(text, marks)).toEqual([]);
}
