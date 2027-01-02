// 通用角色目录异常验收。所有正常响应由实际后端产生，网络测试只改变到达时间或中断请求。
import type { Page, Route } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { headline } from './directory-row.tools';
import {
  capture,
  control,
  create,
  edit,
  fill,
  find,
  input,
  isCall,
  listed,
  login,
  open,
  row,
  sample,
  save,
} from './holo-directory.tools';

test.use({
  channel: 'chrome',
  locale: 'zh-CN',
  trace: 'off',
  viewport: { height: 900, width: 1440 },
});
test.setTimeout(180_000);

// 测试数据专用的原名和新名，绝不操作已存在的其他角色。
const before = `并发原版${sample}`;
const after = `并发保留${sample}`;
const stale = `并发过期${sample}`;

// 先在两个真实页签中打开相同修订的对象。
async function editing(page: Page, value: string) {
  await open(page, 'roles');
  const target = await find(page, 'roles', before);
  await edit(page, before);
  await fill(page, 'name', value);
  return target;
}

// 早先打开的编辑不能覆盖其他页签已经保存的新值。
async function conflict(other: Page, id: number) {
  const response = other.waitForResponse((r) =>
    isCall(r, 'PUT', `roles/${id}`),
  );
  await control(other, 'save').click();
  const rejected = await response;
  expect(rejected.status()).toBe(409);
  await expect(
    other.getByText(/冲突|已变更|已更新|刷新后重试/).first(),
  ).toBeVisible();
  await capture(other, '08-stale-edit');
  await other.reload();
  const result = await find(other, 'roles', after);
  expect(result.id).toBe(id);
  await expect(row(other, stale)).toHaveCount(0);
}

// 用独立标签页验证同一角色的乐观并发保护。
test('两个页签编辑同一角色，后提交的过期版本被拒绝', async ({ page }) => {
  await login(page);
  await open(page, 'roles');
  await create(page, before, `race${sample}`);
  const id = await save(page, 'roles');
  const other = await page.context().newPage();
  try {
    await other.goto(page.url());
    const current = await editing(page, after);
    const old = await editing(other, stale);
    expect(current.version).toBe(old.version);
    await save(page, 'roles', id);
    await conflict(other, id);
  } finally {
    await other.close();
  }
});

// 中断真实搜索请求，确认错误态区别于空列表，重试后可恢复。
async function failure(page: Page, keyword: string) {
  const url = (path: URL) =>
    path.pathname.endsWith('/admin/v1/roles') &&
    path.searchParams.get('keyword') === keyword;
  await page.route(url, (route) => route.abort('failed'));
  await input(page, 'keyword').fill(keyword);
  await control(page, 'search').click();
  await expect(control(page, 'load-error')).toBeVisible();
  await expect(control(page, 'empty')).toHaveCount(0);
  await capture(page, '09-load-failed');
  await page.unroute(url);
  const retry = listed(page, 'roles', keyword);
  await control(page, 'retry').click();
  const ok = await retry;
  expect(ok.status()).toBe(200);
  await expect(row(page, keyword)).toBeVisible();
  await expect(control(page, 'load-error')).toHaveCount(0);
}

// 在真实网络响应到达前设置两个可控同步点，避免依赖固定睡眠时间。
function latch() {
  let release = () => {};
  const ready = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { ready, release };
}

// 第一份真实响应留待第二次查询完成后交给页面。
async function delayed(page: Page, first: string, second: string) {
  const arrived = latch();
  const resume = latch();
  const sent = latch();
  const url = (path: URL) =>
    path.pathname.endsWith('/admin/v1/roles') &&
    path.searchParams.get('keyword') === first;
  const wait = async (route: Route) => {
    const response = await route.fetch();
    expect(response.status()).toBe(200);
    arrived.release();
    await resume.ready;
    await route.fulfill({ response });
    sent.release();
  };
  await page.route(url, wait);
  await overlap(page, { arrived, first, resume, second });
  await sent.ready;
  await page.unroute(url, wait);
  await assertLatest(page, first, second);
}

// 先第一条请求，后第二条响应。出现断言失败也要释放第一条请求。
async function overlap(
  page: Page,
  inputSet: {
    arrived: ReturnType<typeof latch>; // 首条请求已经受理
    first: string; // 旧筛选词
    resume: ReturnType<typeof latch>; // 允许旧响应送达
    second: string; // 新筛选词
  },
) {
  try {
    await input(page, 'keyword').fill(inputSet.first);
    await control(page, 'search').click();
    await inputSet.arrived.ready;
    await find(page, 'roles', inputSet.second);
  } finally {
    inputSet.resume.release();
  }
}

// 旧响应只能被丢弃。以两帧重绘后屏幕和计数为准。
async function assertLatest(page: Page, first: string, second: string) {
  await page.evaluate(
    () =>
      new Promise<void>((done) =>
        requestAnimationFrame(() => requestAnimationFrame(() => done())),
      ),
  );
  await expect(row(page, first)).toHaveCount(0);
  await expect(row(page, second)).toBeVisible();
  await expect(headline(page)).toContainText('1');
  await capture(page, '10-latest-search');
}

// 读失败保留可重试入口，恢复后再逐条测试迟到响应。
test('目录网络失败可重试，迟到的响应不能覆盖新搜索', async ({ page }) => {
  await login(page);
  await open(page, 'roles');
  const first = `先发后至${sample}`;
  const second = `当前查询${sample}`;
  await create(page, first, `slow${sample}`);
  await save(page, 'roles');
  await create(page, second, `fast${sample}`);
  await save(page, 'roles');
  await failure(page, second);
  await delayed(page, first, second);
});
