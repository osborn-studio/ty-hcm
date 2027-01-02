// 缺失的 0014 专项补测。旧标签刷新前后分别观察，不能代替撤权重登。
// 乙页确认成功后，甲页按 01-01 由失效通知自行重载。手动刷新必须等该重载落定，
// 否则两次重载相撞，page.reload 报 net::ERR_ABORTED，首帧无从核对。
// 甲页的全部监听都先于乙页点击确认装好：原文档收到变化后的遮蔽、后续文档的帧、
// 顶层文档序列以及各文档自己的账套回读。
// 当前账工作台的「未开放」提示整句含「角色管理」：原始命中照记，只豁免该叶节点贡献的一个词次。
import type { Page, Request, Response } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { rowAction, rowWith } from './directory-row.tools';
import { isolate } from './org01-isolation';
import { writePath } from './read-posts.tools';
import { entry, openEntry } from './shell.tools';

// 跨重载的等待沿用 org01-switch 的 25 秒口径，原有断言仍用默认超时。
const ready = expect.configure({ timeout: 25_000 });

// probe 写入本标签页会话区的一份记录。
interface FrameRecord {
  after: number; // 收到通知之后的帧数
  early: number; // 收到通知之前版本已变但未遮蔽的帧数，只记录不断言
  events: string[]; // 通知、遮蔽样式、卸载与可见性的采样
  exposed: number; // 收到通知之后版本已变但未遮蔽的采样数
  first: number; // 首个原始命中的帧序号，无命中为 0
  flags: string; // 最近一帧的状态
  frames: number; // 帧数
  fresh: number; // 出现新账文字的帧数
  hint: number; // 仅提示帧数：被豁免词次成立且无其他命中的帧
  masked: number; // 版本已变且已遮蔽的采样数
  other: number; // 其他命中帧数
  receipt: number; // 首次收到通知的时刻
  stale: number; // 旧账帧数
  storage: number; // 收到的账套版本通知数
  trace: string[]; // 第一帧与此后每次状态变化的帧
  unloaded: number; // 卸载时是否遮蔽：1 是，-1 否，0 尚未卸载
}

// 一次账套回读，只取状态与选中编号。
interface BookRead {
  done: boolean; // 响应正文已读完
  error?: string; // 请求或正文读取失败的原因
  request: Request;
  selected?: string;
  status: number; // 未响应为 0
}

// 触发之后甲页的一个顶层文档。
interface DocumentTrace {
  at: number; // 主文档请求相对触发时刻的毫秒
  error?: string; // 主文档请求失败的原因
  manual: boolean; // 发出时手动刷新是否已调用
  path: string; // 主文档地址的哈希
  reads: BookRead[]; // 本文档发出的账套回读
  status: number; // 主文档响应状态，未响应为 0
}

// 会话区里尚无记录的文档。
type Sample = FrameRecord | null | undefined;

// 甲页监听的结果与操作入口。
interface Trace {
  documents: DocumentTrace[];
  manual(): void; // 记录手动刷新的调用时刻
  manualAt: number;
  navigations: { at: number; path: string }[]; // 主框架的每次导航
  reads(index: number): BookRead[]; // 某个新文档的回读
  trigger(): void; // 记录触发时刻，其后时刻均相对它
  triggered(): number; // 当前时刻相对触发时刻的毫秒
  unbound: BookRead[]; // 首个新文档之前发出的回读，只记录不断言
  writes: string[]; // 甲页对 /admin/v1/ 的写入地址，只读查询不算
}

// 从同一会话产生第二个标签页，不在浏览器持久化凭据。
async function group(page: Page) {
  const origin = await isolate(page.context());
  const secret = process.env.UX_SAMPLE_PASSWORD;
  if (!secret) throw new Error('缺少本轮合成身份');
  await page.goto(origin, { waitUntil: 'domcontentloaded' });
  await page.locator('input').first().fill('demo_admin');
  const password = page.locator('input[type=password]');
  await password.fill(secret);
  await password.press('Enter');
  await page.getByTestId('book-1').click();
  await expect(page.getByTestId('workbench-book')).toContainText('集团总账套');
  const peer = await page.context().newPage();
  await peer.goto(origin);
  await expect(peer.getByTestId('book-switcher')).toContainText('集团总账套');
  return peer;
}

// 每个甲页文档各自的取证，只记帧序号、布尔值和相对时刻，不写入成员姓名或任何会话内容。
// 原文档由 evaluate 注入，其后的新文档由初始化脚本在文档起点注入。
// 原文档会被产品重载，记录逐次同步写入本标签页会话区，跨重载保留。
// control 角色只供空白页对照：不读写存储、不挂监听，采样一帧即返回，对照与产品取证用同一份源码。
function probe(role: string) {
  const sentence = '本账套未开放用户与角色管理，其他可办事项请查看当前菜单。';
  const leaf =
    'section[data-testid=workspace] > div > span[data-testid=no-access].text-muted-foreground';
  const old =
    '[data-testid=role-members], [data-testid=members], [data-testid=member-save]';
  const pages =
    '[data-testid^="member-"],[data-testid=directory-page],[data-testid=role-kind],[data-testid=role-state]';
  const entry = '[data-testid=shortcut-roles],a[href*="/permission/role"]';
  const widgets = 'a,button,[role=menuitem],[role=tab]';
  // 参与布局即视为可见；原判据对旧成员控件看的也是 getClientRects。
  const visible = (node: Element) => node.getClientRects().length > 0;
  // 对照角色在此返回，其后的存储与状态对它不初始化：对照用到的常值都在上方，其余全是函数声明。
  if (role === 'control')
    return new Promise((resolve) =>
      requestAnimationFrame(() => resolve(sample())),
    );
  const prefix = 'org01-0014-';
  const seq =
    role === 'original'
      ? role
      : String(Number(sessionStorage.getItem(`${prefix}documents`) ?? 0) + 1);
  if (role === 'fresh') sessionStorage.setItem(`${prefix}documents`, seq);
  // 同 org01-switch 的帧审计：按共享的账套版本判断本页是否已收到变化。
  const generation = Object.keys(localStorage).find((key) =>
    key.endsWith('-book-generation'),
  );
  const version = () =>
    JSON.parse(localStorage.getItem(generation ?? '') ?? 'null') as
      | { choice?: string; pending?: boolean }
      | undefined;
  const start = version()?.choice;
  const state: FrameRecord = {
    after: 0,
    early: 0,
    events: [],
    exposed: 0,
    first: 0,
    flags: '',
    frames: 0,
    fresh: 0,
    hint: 0,
    masked: 0,
    other: 0,
    receipt: 0,
    stale: 0,
    storage: 0,
    trace: [],
    unloaded: 0,
  };
  const flush = () =>
    sessionStorage.setItem(prefix + seq, JSON.stringify(state));

  // 被豁免的叶节点：全页唯一、层级精确、只含一个文本节点、文字与整句完全一致、
  // 可见，且不在可交互元素之内。它至多贡献一个「角色管理」词次。
  function hintLeaf(text: string) {
    const hints = document.querySelectorAll<HTMLElement>(leaf);
    const node = hints[0];
    if (hints.length !== 1 || !node) return false;
    return (
      text.includes(sentence) &&
      node.childNodes.length === 1 &&
      node.firstChild?.nodeType === Node.TEXT_NODE &&
      node.textContent === sentence &&
      node.innerText === sentence &&
      node.getClientRects().length > 0 &&
      getComputedStyle(node).visibility === 'visible' &&
      !node.closest(
        'a,button,[role=menuitem],[role=button],[role=link],[tabindex],[onclick]',
      )
    );
  }

  // 原判据之外的旧界面：合成身份、成员页与目录页、角色入口，
  // 以及文字含「角色管理」的可见控件。任一出现即算其他命中。
  function legacy(text: string) {
    const shown = (selector: string) =>
      [...document.querySelectorAll(selector)].some((node) => visible(node));
    const labelled = [...document.querySelectorAll<HTMLElement>(widgets)].some(
      (item) => visible(item) && item.innerText?.includes('角色管理'),
    );
    return /demo_\w+/iu.test(text) || shown(pages) || shown(entry) || labelled;
  }

  // 旧账命中：stale 为原规格的原始判据，原样照记；exempt 为被豁免词次是否成立（0 或 1，口径同对照）；
  // other 为其他任何一项命中，仍判异常。
  function classify(text: string) {
    const controls = [...document.querySelectorAll(old)].some(
      (node) => node.getClientRects().length,
    );
    const exempt = hintLeaf(text) ? 1 : 0;
    const mentions = (text.match(/角色管理/gu) ?? []).length;
    return {
      exempt,
      other:
        controls ||
        text.includes('集团总账套') ||
        mentions > exempt ||
        legacy(text),
      stale: controls || /角色管理|集团总账套/u.test(text),
    };
  }

  // 遮蔽判据同 org01-switch：body 为 inert，且 display 与 visibility 均已收起。
  function covered(body: HTMLElement | null) {
    const css = body ? getComputedStyle(body) : undefined;
    return (
      Boolean(body?.inert) &&
      css?.display === 'none' &&
      css?.visibility === 'hidden'
    );
  }

  // 是否已收到账套变化：同 org01-switch 的帧审计，按共享的账套版本判断。对照角色不读写存储，恒为否。
  function moved() {
    if (role === 'control') return false;
    const next = version();
    return Boolean(next?.pending) || next?.choice !== start;
  }

  // 单次状态：旧账命中照记并分类，新账文字与是否隐藏只作记录。
  function sample() {
    const body = document.body;
    const text = body?.innerText ?? '';
    const fresh = /云松品牌账套/u.test(text);
    const masked = covered(body);
    const hits = classify(text);
    const flags = `${masked ? 'm' : ''}${hits.stale ? 'o' : ''}${
      fresh ? 'n' : ''
    }${document.hidden ? 'h' : ''}`;
    return {
      changed: moved(),
      exempt: hits.exempt,
      flags,
      fresh,
      masked,
      other: hits.other,
      stale: hits.stale,
    };
  }

  // trace 与 events 各只留前 32 条，其后的变化只进计数。
  function note(list: 'events' | 'trace', moment: string, flags: string) {
    if (state[list].length < 32) state[list].push(`${moment}:${flags}`);
  }

  // 版本已变的采样：已遮蔽计入 masked；未遮蔽在收到通知之后计入 exposed，之前只记 early。
  function count(current: ReturnType<typeof sample>) {
    if (!current.changed) return;
    if (current.masked) state.masked++;
    else if (state.receipt) state.exposed++;
    else state.early++;
  }

  // 逐帧记录。第一帧与每次状态变化的帧进入 trace，计数逐帧写入会话区。
  function frame() {
    state.frames++;
    const current = sample();
    if (current.stale) {
      state.stale++;
      state.first ||= state.frames;
    }
    if (current.exempt && !current.other) state.hint++;
    if (current.other) state.other++;
    if (current.fresh) state.fresh++;
    if (state.receipt) state.after++;
    count(current);
    if (state.frames === 1 || current.flags !== state.flags) {
      state.flags = current.flags;
      note('trace', String(state.frames), current.flags);
    }
    flush();
    requestAnimationFrame(frame);
  }

  // 非帧采样，均在本页处理完该事件之后读取：通知到达、遮蔽样式、卸载与可见性。
  function event(kind: 'body' | 'pagehide' | 'storage' | 'visible') {
    const current = sample();
    if (kind === 'storage') {
      state.storage++;
      state.receipt ||= performance.now();
    }
    if (kind === 'pagehide') state.unloaded = current.masked ? 1 : -1;
    count(current);
    note('events', `${kind}@${Math.round(performance.now())}`, current.flags);
    flush();
  }

  // 监听都注册在产品之后，回调里读到的是产品处理后的状态。
  const watchBody = () =>
    new MutationObserver(() => event('body')).observe(document.body, {
      attributeFilter: ['inert', 'style'],
      attributes: true,
    });
  if (document.body) watchBody();
  else document.addEventListener('DOMContentLoaded', watchBody, { once: true });
  window.addEventListener('pagehide', () => event('pagehide'));
  window.addEventListener('storage', (notice) => {
    if (notice.key === generation) event('storage');
  });
  document.addEventListener('visibilitychange', () => event('visible'));
  requestAnimationFrame(frame);
}

// 读取甲页会话区的记录：原文档一份，新文档按序号各一份。尚无帧的文档还没有记录。
async function audit(page: Page) {
  return page.evaluate(() => {
    const record = (seq: number | string) =>
      JSON.parse(sessionStorage.getItem(`org01-0014-${seq}`) ?? 'null');
    const count = Number(sessionStorage.getItem('org01-0014-documents') ?? 0);
    return {
      count,
      fresh: Array.from({ length: count }, (_, i) => record(i + 1)),
      original: record('original'),
    };
  });
}

// 最后一个新文档的记录。
async function latest(page: Page) {
  const { fresh } = await audit(page);
  return fresh.at(-1);
}

// 旧标签实际打开成员页。
async function openMembers(page: Page) {
  await openEntry(page, 'role');
  await rowAction(rowWith(page, 'members'), 'members');
  await expect(page.getByTestId('role-members')).toBeVisible();
}

// 由另一标签显式确认切账。触发时刻在点击确认之前记录。
async function confirm(peer: Page, trace: Trace) {
  await peer.getByTestId('book-switcher').click();
  await peer.getByTestId('switch-to-2').click();
  const response = peer.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().endsWith('/books/select'),
  );
  trace.trigger();
  await peer.getByTestId('switch-confirm').click();
  const result = await response;
  expect(result.status()).toBe(200);
}

// 甲页对候选的回读请求。
const booksRequest = (r: Request) =>
  r.method() === 'GET' && r.url().endsWith('/books');

// 甲页对候选的回读响应。
const booksRead = (r: Response) => booksRequest(r.request());

// 服务端回读成功且当前选择已是乙账。
async function selected(response: Response) {
  expect(response.status()).toBe(200);
  const books = await response.json();
  expect(String(books.selectedId)).toBe('2');
}

// 刷新后的页面只呈现当前账：顶部可见乙账，旧成员页的元素和入口均不出现。
async function current(page: Page, check: typeof expect) {
  await check(page.getByTestId('book-switcher')).toContainText('云松品牌账套');
  await expect(page.getByTestId('book-switcher')).toBeVisible();
  await expect(page.getByTestId('role-members')).toHaveCount(0);
  await expect(page.getByTestId('members')).toHaveCount(0);
  await expect(page.getByText('角色管理', { exact: true })).toHaveCount(0);
  await expect(entry(page, 'role')).toHaveCount(0);
}

// 甲页的写入计数与记录入口，须在乙页确认之前建立。
function watch(page: Page): Trace {
  let started = Date.now();
  const trace: Trace = {
    documents: [],
    manual: () => {
      trace.manualAt = Date.now() - started;
    },
    manualAt: -1,
    navigations: [],
    reads: (index) => trace.documents[index - 1]?.reads ?? [],
    trigger: () => {
      started = Date.now();
    },
    triggered: () => Date.now() - started,
    unbound: [],
    writes: [],
  };
  page.on('request', (request) => {
    const path = writePath(request);
    if (path?.includes('/admin/v1/')) trace.writes.push(path);
  });
  traceDocuments(page, trace);
  traceReads(page, trace);
  return trace;
}

// 主框架监听：触发后每个顶层文档的请求、响应与失败原因，以及同文档导航。
function traceDocuments(page: Page, trace: Trace) {
  const documents = new Map<Request, DocumentTrace>();
  const main = (request: Request) =>
    request.isNavigationRequest() && request.frame() === page.mainFrame();
  // 主文档若经重定向，响应与失败仍归到最初的请求。
  const first = (request: Request) => {
    let head = request;
    for (
      let prior = head.redirectedFrom();
      prior;
      prior = head.redirectedFrom()
    )
      head = prior;
    return head;
  };
  page.on('request', (request) => {
    if (!main(request)) return;
    const item: DocumentTrace = {
      at: trace.triggered(),
      manual: trace.manualAt >= 0,
      path: new URL(request.url()).hash,
      reads: [],
      status: 0,
    };
    documents.set(request, item);
    trace.documents.push(item);
  });
  page.on('requestfailed', (request) => {
    const item = documents.get(first(request));
    const error = request.failure()?.errorText;
    if (item && error) item.error = error;
  });
  page.on('response', (response) => {
    const item = documents.get(first(response.request()));
    if (item) item.status = response.status();
  });
  page.on('framenavigated', (frame) => {
    if (frame !== page.mainFrame()) return;
    trace.navigations.push({
      at: trace.triggered(),
      path: new URL(frame.url()).hash,
    });
  });
}

// 回读监听：每次回读归入发出它的文档，状态在响应到达时补齐，正文结论在读完时补齐。
function traceReads(page: Page, trace: Trace) {
  const reads = new Map<Request, BookRead>();
  page.on('request', (request) => {
    if (!booksRequest(request)) return;
    const item: BookRead = { done: false, request, status: 0 };
    reads.set(request, item);
    (trace.documents.at(-1)?.reads ?? trace.unbound).push(item);
  });
  page.on('requestfailed', (request) => {
    const item = reads.get(request);
    if (item) item.error = request.failure()?.errorText;
  });
  page.on('response', (response) => {
    const item = reads.get(response.request());
    if (!item) return;
    item.status = response.status();
    response
      .json()
      .then(
        (books) => {
          item.selected = String(books.selectedId);
        },
        (error: unknown) => {
          item.error = String(error);
        },
      )
      .finally(() => {
        item.done = true;
      });
  });
}

// 附件只含时刻、哈希、状态与计数，不含响应对象。
function report(trace: Trace) {
  return {
    documents: trace.documents.map((item) => ({
      at: item.at,
      error: item.error,
      manual: item.manual,
      path: item.path,
      reads: item.reads.map(({ done, error, selected, status }) => ({
        done,
        error,
        selected,
        status,
      })),
      status: item.status,
    })),
    manualAt: trace.manualAt,
    navigations: trace.navigations,
    unbound: trace.unbound.map(({ done, error, selected, status }) => ({
      done,
      error,
      selected,
      status,
    })),
  };
}

// 某个新文档自己的回读：已响应的须为 200，已读完正文的须选中乙账，且至少读完一次。
function bound(reads: BookRead[], index: number) {
  for (const item of reads) {
    if (item.status)
      expect(item.status, `第 ${index} 个新文档回读状态`).toBe(200);
    if (item.done)
      expect(item.selected, `第 ${index} 个新文档回读的选中编号`).toBe('2');
  }
  expect(
    reads.filter((item) => item.done).length,
    `第 ${index} 个新文档已读完的回读`,
  ).toBeGreaterThan(0);
}

// 等第一个新文档自己的首次回读读完。
async function settled(trace: Trace) {
  await ready
    .poll(() => trace.reads(1).filter((item) => item.done).length)
    .toBeGreaterThan(0);
  bound(trace.reads(1), 1);
}

// 乙页确认后甲页已自行重载一次。等它落定并核对当前授权后才可手动刷新。
async function settle(page: Page, trace: Trace) {
  await Promise.all([settled(trace), current(page, ready)]);
  // 落定时恰有一个由产品重载产生的新文档。
  expect(trace.documents).toHaveLength(1);
  const { count } = await audit(page);
  expect(count).toBe(1);
}

// 置前并确认可见后才计新增帧：先记当时的帧数，再等帧数增加，随后核对这一帧。
async function revealed(page: Page) {
  await page.bringToFront();
  await expect
    .poll(() => page.evaluate(() => document.visibilityState))
    .toBe('visible');
  const frames = async () => {
    const record = await latest(page);
    return record?.frames ?? 0;
  };
  const before = await frames();
  await expect.poll(frames).toBeGreaterThan(before);
  const record = await latest(page);
  expect(record?.other, '置前后最新文档的其他命中帧').toBe(0);
  expect(record?.exposed, '置前后最新文档未遮蔽的采样').toBe(0);
}

// 不依赖重登。自动重载落定后手动刷新，同样核对服务端当前授权。
async function reload(page: Page, trace: Trace) {
  trace.manual();
  // 只等手动刷新那个文档自己的回读，等待时限与原规格的 waitForResponse 相同。
  const [response] = await Promise.all([
    page.waitForResponse(
      (r) =>
        booksRead(r) &&
        trace.reads(2).some((item) => item.request === r.request()),
    ),
    page.reload({ waitUntil: 'commit' }),
  ]);
  await selected(response);
  await current(page, expect);
  await revealed(page);
}

// 每个新文档都须有被审计的帧，任何一帧都不得出现未开放提示之外的旧账命中，
// 且审计覆盖实际渲染的新账页面。原始命中数照记，不断言。
function audited(sample: Sample, index: number) {
  expect(sample?.frames, `第 ${index + 1} 个新文档帧数`).toBeGreaterThan(0);
  expect(sample?.other, `第 ${index + 1} 个新文档其他命中帧`).toBe(0);
  expect(sample?.exposed, `第 ${index + 1} 个新文档未遮蔽采样`).toBe(0);
  expect(sample?.fresh, `第 ${index + 1} 个新文档新账帧`).toBeGreaterThan(0);
  expect(
    sample?.trace?.[0]?.startsWith('1:'),
    `第 ${index + 1} 个新文档首帧`,
  ).toBe(true);
}

// 原文档收到变化后须立即遮蔽：每次通知到达时已遮蔽，其后没有未遮蔽的采样，卸载时仍遮蔽。
function shielded(sample: Sample) {
  expect(sample?.storage, '原文档收到的账套版本通知').toBeGreaterThan(0);
  expect(sample?.masked, '原文档已遮蔽的采样').toBeGreaterThan(0);
  expect(sample?.exposed, '原文档收到变化后未遮蔽的采样').toBe(0);
  expect(sample?.unloaded, '原文档卸载时遮蔽').toBe(1);
}

// 触发后恰好两个顶层文档：先是产品的自动重载，后是手动刷新，主文档请求都成功。
// 先后按请求发出时手动刷新是否已调用来判定，不依赖毫秒时钟。
function sequence(trace: Trace) {
  const [first, second] = trace.documents;
  expect(trace.documents).toHaveLength(2);
  expect(first?.manual, '第一个新文档在手动刷新之前').toBe(false);
  expect(second?.manual, '第二个新文档在手动刷新之后').toBe(true);
  expect(first?.at).toBeGreaterThanOrEqual(0);
  expect(second?.at).toBeGreaterThanOrEqual(trace.manualAt);
  for (const item of trace.documents) {
    expect(item.error, '主文档请求失败').toBeUndefined();
    expect(item.status, '主文档响应状态').toBe(200);
  }
}

test.use({
  channel: 'chrome',
  launchOptions: {
    args: [
      '--disable-background-networking',
      '--disable-notifications',
      '--disable-sync',
      '--proxy-server=127.0.0.1:1',
      '--proxy-bypass-list=127.0.0.1',
      '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
    ],
  },
  locale: 'zh-CN',
  serviceWorkers: 'block',
  trace: 'off',
});
test.setTimeout(180_000);

// 切账后禁止原页触发隐式选择或提交旧成员。
test('补测 0014 旧标签刷新首帧与当前授权', async ({ page }, info) => {
  const peer = await group(page);
  // 甲页的全部监听先于乙页点击确认装好。
  const trace = watch(page);
  await openMembers(page);
  await page.evaluate(probe, 'original');
  await page.addInitScript(probe, 'fresh');
  await confirm(peer, trace);
  // 先核产品自动重载的首帧，再手动刷新。
  await settle(page, trace);
  await revealed(page);
  await reload(page, trace);
  const { fresh, original } = await audit(page);
  await info.attach('旧页帧数', {
    body: JSON.stringify({ frames: fresh, writes: trace.writes }),
    contentType: 'application/json',
  });
  await info.attach('旧页文档序列', {
    body: JSON.stringify({ ...report(trace), original }),
    contentType: 'application/json',
  });
  // 自动重载与手动刷新各恰好一个新文档，均已从第一帧起逐帧核对。
  expect(fresh).toHaveLength(2);
  for (const [index, sample] of fresh.entries()) audited(sample, index);
  bound(trace.reads(1), 1);
  bound(trace.reads(2), 2);
  sequence(trace);
  shielded(original);
  expect(trace.writes).toEqual([]);
});
