// 双视口只使用本轮回环代理、合成目录与独立账号。测试证据只写数字和枚举。
import type { Locator, Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import { appendFileSync } from 'node:fs';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { openMore, pageName } from './directory-row.tools';
import { isolate } from './org01-isolation';
import { type Entry, openEntry } from './shell.tools';

const viewports = [
  { height: 768, id: 4, name: '张三', width: 1366 },
  { height: 1080, id: 5, name: '王欣', width: 1920 },
];
type Sample = (typeof viewports)[number];
const editor = 'enterprise-users/editor';
const direct = 'enterprise-access';

// 使用当前可见页面，排除 KeepAlive 内隐藏目录。
function control(page: Page, id: string) {
  return page.getByTestId(id).filter({ visible: true });
}

// 输出真实测量，外部运行单可另收集不含原文的结果。
async function evidence(name: string, value: object) {
  const body = JSON.stringify({ name, test: test.info().title, ...value });
  if (process.env.HR01_RESULTS)
    appendFileSync(process.env.HR01_RESULTS, `${body}\n`);
  await test.info().attach(name, { body, contentType: 'application/json' });
}

// 每个用例独立上下文，双端口运行单在首次导航前校验。
async function signIn(page: Page, sample: Sample) {
  const origin = await isolate(page.context());
  const secret = process.env.UX_SAMPLE_PASSWORD;
  if (!secret) throw new Error('缺少本轮合成身份');
  await page.setViewportSize({ height: sample.height, width: sample.width });
  page.setDefaultTimeout(30_000);
  await login(page, origin, secret);
  expect(await page.evaluate(() => window.devicePixelRatio)).toBe(1);
  await evidence('home', {
    chrome: page.context().browser()?.version(),
    height: sample.height,
    width: sample.width,
  });
}

// 首页真实登录并显式选账。
async function login(page: Page, origin: string, secret: string) {
  await page.goto(origin, { timeout: 90_000, waitUntil: 'domcontentloaded' });
  await page.locator('input').first().fill('demo_admin', { timeout: 120_000 });
  const password = page.locator('input[type=password]');
  await password.fill(secret);
  await password.press('Enter');
  await page.getByTestId('book-1').click();
  await expect(page.getByTestId('workbench-book')).toContainText('集团总账套', {
    timeout: 30_000,
  });
}

// 目录名称对应的顶栏入口，岗位在组织入口的第二行。
const directories: Record<string, [Entry, string?]> = {
  岗位管理: ['org', '岗位'],
  用户管理: ['user'],
  角色管理: ['role'],
};

// 从顶栏入口进入实际目录。
async function openDirectory(page: Page, name: string) {
  await openEntry(page, ...(directories[name] ?? ['today']));
  await expect(pageName(page)).toHaveText(name);
}

// 严格匹配接口和动词，筛选参数不改变路径。
function reply(page: Page, path: string, method = 'POST') {
  return page.waitForResponse(
    (r) =>
      r.request().method() === method &&
      new URL(r.url()).pathname === `/admin/v1/${path}`,
  );
}

// 使用实际创建字段，新建无权普通用户或有组织的岗位。
async function create(page: Page, name: string, position: boolean) {
  await control(page, 'create').click();
  await fillSample(page, name, position);
  const saved = reply(page, position ? 'positions' : 'users');
  await control(page, 'save').click();
  const response = await saved;
  expect(response.status()).toBe(200);
  await expect(control(page, 'save')).toHaveCount(0);
}

// 仅向本次新建的虚构对象写入合成名称。
async function fillSample(page: Page, name: string, position: boolean) {
  const suffix = randomUUID().slice(0, 8);
  const field = (key: string) => control(page, `field-${key}`).locator('input');
  if (position) {
    await field('name').fill(name);
    await field('code').fill(`job_${suffix}`);
    await field('orgUnitId').click();
    await field('orgUnitId').press('ArrowDown');
    await field('orgUnitId').press('Enter');
  } else {
    await field('username').fill(`long_${suffix}_keyboard_keyboard_keyboard`);
    await field('realname').fill(name);
    await field('password').fill(randomUUID());
  }
}

// 以实际可见首列取得稳定行号，主表和固定列分别定位。
async function filter(page: Page, name: string) {
  await control(page, 'keyword').fill(name);
  await control(page, 'search').click();
  const cell = control(page, 'directory-name')
    .filter({ hasText: name })
    .first();
  await expect(cell).toHaveText(name);
  const id = await cell.locator('xpath=ancestor::tr[1]').getAttribute('rowid');
  if (!id || !/^\d+$/u.test(id)) throw new Error('缺稳定行号');
  return { cell, id };
}

// 读取窗口边界、滚动宽度和实际命中，包含固定列遮挡。
async function measure(node: Locator) {
  await expect(node).toBeVisible();
  return node.evaluate(readBox);
}

// 仅使用浏览器内 DOM 和可见视口。
function readBox(el: Element) {
  const { bottom, height, right, width, x, y } = el.getBoundingClientRect();
  const hit = [0.05, 0.5, 0.95].every((k) =>
    el.contains(document.elementFromPoint(x + width * k, y + height / 2)),
  );
  const inside =
    x >= 0 && y >= 0 && right <= innerWidth && bottom <= innerHeight;
  const scroller = el.closest('.vxe-table--body-wrapper');
  return {
    bottom,
    clientWidth: scroller?.clientWidth,
    height,
    hit,
    inside,
    right,
    scrollLeft: scroller?.scrollLeft,
    scrollWidth: scroller?.scrollWidth,
    width,
    x,
    y,
  };
}

// VXE 可能生成同名镜像节点，只允许点中无遮挡的实际控件。
async function action(page: Page, id: string, key: string) {
  const matches = page.locator(`tr[rowid="${id}"]`).getByTestId(key);
  await expect(matches.first()).toBeAttached();
  // 次要动作收在「更多」里，先展开这一行，等行高撑开、能点到再量取。
  const shown = page.locator(
    `tr[rowid="${id}"] [data-testid="${key}"]:visible`,
  );
  if ((await shown.count()) === 0) {
    await openMore(page.locator(`tr[rowid="${id}"]`));
    await expect
      .poll(() => shown.first().evaluate(readBox))
      .toMatchObject({ hit: true });
  }
  for (const node of await matches.all()) {
    if (!(await node.isVisible())) continue;
    const box = await measure(node);
    if (box.hit) return node;
  }
  throw new Error(`指定行操作被遮挡 ${key}`);
}

// 真实键盘全称、同行几何与纵横双向位置。
async function geometry(page: Page, name: string, position: boolean) {
  const loaded = reply(page, position ? 'positions' : 'users', 'GET');
  const { cell, id } = await filter(page, name);
  const response = await loaded;
  expect(response.status()).toBe(200);
  // 新建回读和筛选可能短暂共用同一行，等唯一结果稳定后再量取同一帧。
  await expect(
    control(page, 'directory-name').filter({ hasNotText: name }),
  ).toHaveCount(0);
  await expect(cell).toHaveText(name);
  await cell.evaluate(async () => {
    await new Promise(requestAnimationFrame);
    await new Promise(requestAnimationFrame);
  });
  await cell.focus();
  await expect(cell).toBeFocused();
  await expect(cell).toHaveAttribute('aria-label', name);
  await expect(cell).toHaveAttribute('title', name);
  for (const key of position ? ['edit'] : ['edit', 'access-detail']) {
    const target = await action(page, id, key);
    // 展开后的次要动作排在第二行，按整行高度核对，不再只对名称那一行。
    const line = page.locator(`tr[rowid="${id}"]`).first();
    const [button, label, whole] = await Promise.all([
      measure(target),
      measure(cell),
      line.evaluate(readBox),
    ]);
    await evidence('geometry', { button, id, key, label });
    expect(label).toMatchObject({ hit: true, inside: true, scrollLeft: 0 });
    expect(button).toMatchObject({ hit: true, inside: true });
    expect(label.right).toBeLessThanOrEqual(button.x);
    expect(button.y).toBeGreaterThanOrEqual(whole.y);
    expect(button.bottom).toBeLessThanOrEqual(whole.bottom);
  }
  return id;
}

// 翻页前后均验证实际焦点和新旧稳定编号。
async function paging(page: Page, path: string) {
  const next = await firstPage(page, path);
  await expect(control(page, 'directory-name').nth(1)).toBeVisible();
  const first = control(page, 'directory-name').first();
  await first.focus();
  const previous = await first.elementHandle();
  if (!previous) throw new Error('旧焦点无法定位');
  const old = await first.evaluate((el) =>
    el.closest('tr')?.getAttribute('rowid'),
  );
  await next.press('Enter');
  await expect
    .poll(() => previous.evaluate((el) => el.isConnected))
    .toBe(false);
  await first.focus();
  await expect(first).toBeFocused();
  const current = await first.evaluate((el) =>
    el.closest('tr')?.getAttribute('rowid'),
  );
  expect(current).toBeTruthy();
  expect(current).not.toBe(old);
  await evidence('paging', { current, old, path });
}

// 解除筛选并核验翻页入口。
async function firstPage(page: Page, path: string) {
  const loaded = reply(page, path, 'GET');
  await control(page, 'keyword').fill('');
  await control(page, 'search').click();
  const response = await loaded;
  expect(response.status()).toBe(200);
  const next = page.locator('.ant-pagination-item-2:visible');
  await expect(next).toBeVisible();
  return next;
}

// 键盘打开同一行，回读字段及用户权限详情。
async function checkList(page: Page, position: boolean) {
  const name =
    (position
      ? `长岗位😀${'跨店排班考勤核对'.repeat(7)}`
      : `长姓名😀${'门店授权核对'.repeat(5)}`) + randomUUID().slice(0, 8);
  await openDirectory(page, position ? '岗位管理' : '用户管理');
  await create(page, name, position);
  const id = await geometry(page, name, position);
  const editButton = await action(page, id, 'edit');
  await editButton.press('Enter');
  await expect(
    control(page, position ? 'field-name' : 'field-realname').locator('input'),
  ).toHaveValue(name);
  await control(page, 'cancel').click();
  await expect(control(page, 'cancel')).toHaveCount(0);
  if (!position) await inspectRow(page, id, name);
  await paging(page, position ? 'positions' : 'users');
}

// 权限详情正文必须对应同一行。
async function inspectRow(page: Page, id: string, name: string) {
  const accessButton = await action(page, id, 'access-detail');
  await accessButton.press('Enter');
  await expect(control(page, 'access-drawer').locator('h2')).toHaveText(name);
  await page.locator('.ant-drawer-close:visible').click();
  await expect(control(page, 'access-drawer')).toHaveCount(0);
}

// 只复用当前管理人在本轮同源代理上的登录态，禁止重定向和凭据留档。
async function manager(page: Page, sample: Sample) {
  const result = reply(page, 'hcm/my-scopes', 'GET');
  await signIn(page, sample);
  const initial = await result;
  const auth = await initial.request().headerValue('authorization');
  if (!auth) throw new Error('缺少隔离会话');
  const origin = new URL(page.url()).origin;
  return async (path: string, data?: object) => {
    if (origin !== process.env.HR01_ORIGIN) throw new Error('会话来源异常');
    const response = await page.request.fetch(`${origin}/admin/v1/${path}`, {
      data,
      headers: { Authorization: auth },
      maxRedirects: 0,
      method: data ? 'POST' : 'GET',
    });
    expect(response.status(), path).toBe(200);
    return response.json();
  };
}

// 复用本版 demo-catalog 及角色模板的原预览和确认，不复用其他轮次授权。
async function ceiling(call: Awaited<ReturnType<typeof manager>>) {
  const endpoint = 'enterprise-roles/template';
  const view = await call(`${endpoint}?roleId=5`);
  const itemId = 'schedule.view';
  if (view.current?.some((r: { itemId: string }) => r.itemId === itemId))
    return;
  const input = template(view, itemId);
  const reviewed = await call(`${endpoint}/preview`, input);
  await call(`${endpoint}/apply`, {
    ...input,
    guardVersion: reviewed.guardVersion,
  });
}

// 对应本组同版本目录的两个可授权门店。
function template(
  view: { revision: string; role: { version: string } },
  itemId: string,
) {
  return {
    action: 'EDIT',
    expectedVersion: view.role.version,
    reason: '隔离范围核验',
    requestKey: randomUUID(),
    revision: view.revision,
    roleId: 5,
    rules: [
      {
        bookId: '1',
        itemId,
        objectIds: ['river', 'west'],
        sourceVersion: 'integration-0004',
        until: new Date(Date.now() + 21_600_000).toISOString(),
      },
    ],
  };
}

// 等实际成员与授权范围加载，显式选中目标店和有效上限。
async function member(page: Page, sample: Sample) {
  await openDirectory(page, '角色管理');
  const { id } = await filter(page, '门店店长');
  const memberButton = await action(page, id, 'members');
  await memberButton.click();
  const entry = control(page, `member-business-${sample.id}`);
  await entry.click();
  const river = page.locator(
    'input[data-object=river],[data-object=river] input',
  );
  await river.check();
  await expect(river).toBeChecked();
  await expect(
    page.locator('input[data-object=west],[data-object=west] input'),
  ).not.toBeChecked();
  await control(page, 'use-scope-limit').click();
  await expect(control(page, 'scope-expiry')).toContainText('实际截止时间');
  await expect(control(page, 'member-preview')).toBeEnabled();
}

// 原授权路径，统计两个通道的全部预览及确认。
function watchWrites(page: Page) {
  const counts = { apply: 0, preview: 0 };
  page.on('request', (r) => {
    if (r.method() !== 'POST') return;
    const path = new URL(r.url()).pathname;
    for (const prefix of [editor, direct]) {
      if (path === `/admin/v1/${prefix}/preview`) counts.preview++;
      if (path === `/admin/v1/${prefix}/apply`) counts.apply++;
    }
  });
  return counts;
}

// 连续键盘输入保留焦点，不用 fill 恢复焦点。
async function replace(reason: Locator, value: string) {
  await expect(reason).toBeFocused();
  await reason.press('Control+a');
  await reason.press('Backspace');
  if (value) await reason.page().keyboard.insertText(value);
  await expect(reason).toHaveValue(value);
}

// 两行真实换行、光标末端及操作栏遮挡实测。
async function layout(reason: Locator, key: string, error: boolean) {
  const page = reason.page();
  const footer = control(page, `${key}-actions`);
  const input = await measure(reason);
  const actions = await measure(footer);
  const issue = error
    ? await measure(
        control(page, key === 'direct' ? 'direct-issue' : 'user-issue'),
      )
    : undefined;
  const caret = await textCursor(reason);
  await evidence('layout', { actions, caret, input, issue, key });
  expect(caret).toMatchObject({
    atEnd: true,
    full: true,
    lines: error ? 1 : 2,
  });
  for (const box of [input, actions, issue].filter(Boolean))
    expect(box).toMatchObject({ hit: true, inside: true });
  expect(input.bottom).toBeLessThanOrEqual(actions.y);
  if (issue) expect(issue.bottom).toBeLessThanOrEqual(actions.y);
}

// 实测文本选择区、行数及滚动情况。
async function textCursor(reason: Locator) {
  return reason.evaluate((el: HTMLTextAreaElement) => ({
    atEnd: el.selectionStart === el.value.length,
    full: el.scrollHeight <= el.clientHeight + 1,
    lines: el.value.split('\n').length,
    scroll: el.scrollTop,
  }));
}

// 表单内部正反向遍历，关闭控件仍属本层。
async function tabs(reason: Locator) {
  const layer = reason.locator('xpath=ancestor::*[@role="dialog"][1]');
  for (const direction of ['Tab', 'Shift+Tab']) {
    await reason.focus();
    for (let n = 0; n < 18; n++) {
      await reason.page().keyboard.press(direction);
      expect(
        await layer.evaluate((el) => el.contains(document.activeElement)),
        `${direction} ${n}`,
      ).toBe(true);
    }
  }
}

// 先清空触发本地校验，确认可立即继续输入。
async function corrections(page: Page, key: string, reason: Locator) {
  await reason.focus();
  await replace(reason, '第一行');
  await reason.press('Enter');
  await page.keyboard.insertText('第二行');
  await expect(reason).toHaveValue('第一行\n第二行');
  await layout(reason, key, false);
  for (const invalid of key === 'direct'
    ? ['', ' \u0085 ']
    : ['', ' a', 'a ', '\u0085a', 'a\u0000b']) {
    await replace(reason, invalid);
    await control(page, key === 'directory' ? 'save' : `${key}-preview`).press(
      'Enter',
    );
    await expect(reason).toBeFocused();
    if (!invalid) await layout(reason, key, true);
  }
  await replace(reason, '修正');
  await tabs(reason);
}

// 下拉由键盘打开、选值，重开后 Esc 只退出候选。
async function choose(page: Page, id: string) {
  const combo = control(page, id).getByRole('combobox');
  await combo.focus();
  await combo.press('ArrowDown');
  const popup = page.locator('.ant-select-dropdown:visible').last();
  await expect(popup).toBeVisible();
  await expect.poll(async () => measure(popup)).toMatchObject({ inside: true });
  const menu = await measure(popup);
  const box = await measure(control(page, id));
  await evidence('popup', { box, id, menu });
  expect(
    Math.min(Math.abs(menu.y - box.bottom), Math.abs(menu.bottom - box.y)),
  ).toBeLessThan(12);
  await combo.press('Enter');
  await combo.press('ArrowDown');
  await expect(combo).toHaveAttribute('aria-expanded', 'true');
  await combo.press('Escape');
  await expect(popup).toHaveCount(0);
  await expect(combo).toBeFocused();
}

// 初始用户列表和筛选结果可共享同一行，等筛选和关联候选完成后再按键。
async function filterUser(page: Page, name: string) {
  const pending = page.locator(
    '[data-testid=directory-page]:visible .ant-spin-spinning',
  );
  await expect(pending).toHaveCount(0);
  const loaded = reply(page, 'users', 'GET');
  const result = await filter(page, name);
  const response = await loaded;
  expect(response.status()).toBe(200);
  await expect(pending).toHaveCount(0);
  await expect(
    control(page, 'directory-name').filter({ hasNotText: name }),
  ).toHaveCount(0);
  await expect(result.cell).toHaveText(name);
  return result;
}

// 日期输入按浏览器上海时区，与合成账套一致。
async function openDirect(page: Page, sample: Sample) {
  await openDirectory(page, '用户管理');
  const { id } = await filterUser(page, sample.name);
  expect(Number(id)).toBe(sample.id);
  const accessButton = await action(page, id, 'access-detail');
  const loaded = reply(page, 'enterprise-access/panel', 'GET');
  await accessButton.press('Enter');
  const panel = await loaded;
  await evidence('panel', { id, status: panel.status() });
  expect(panel.status()).toBe(200);
  await expect(control(page, 'access-current')).toBeVisible();
  await choose(page, 'direct-item');
  await choose(page, 'direct-object');
  const date = (n: number) =>
    new Date(Date.now() + 28_800_000 + n * 86_400_000).toISOString();
  await control(page, 'direct-until').fill(date(1).slice(0, 16));
  await control(page, 'direct-date-from').fill(date(0).slice(0, 10));
  await control(page, 'direct-date-to').fill(date(1).slice(0, 10));
}

// 在网络层比对原因、幂等键和成功回包，仅留码点长度与状态。
async function submit(page: Page, key: string, reason: string, apply = false) {
  const prefix = key === 'member' ? editor : direct;
  const step = apply ? 'apply' : 'preview';
  const button = submitButton(page, key, apply);
  const response = reply(page, `${prefix}/${step}`);
  await button.press('Enter');
  const result = await response;
  const body = result.request().postDataJSON();
  await evidence(step, {
    equal: body.reason === reason,
    key,
    length: [...body.reason].length,
    status: result.status(),
  });
  expect(result.status()).toBe(200);
  expect(body.reason === reason).toBe(true);
  const requestKey = verifyKey(key, body);
  await evidence('request-key', {
    details: body.allocations?.length ?? 0,
    key,
    step,
    validated: Boolean(requestKey),
  });
  return requestKey;
}

// 原表单各阶段按钮。
function submitButton(page: Page, key: string, apply: boolean) {
  return control(
    page,
    apply
      ? `${key === 'member' ? 'user' : 'direct'}-confirm`
      : `${key}-preview`,
  );
}

// 只声明验收涉及的原始请求字段，凭据和正文不入证据。
interface GrantPayload {
  allocations: { reason: string; requestKey: string }[]; // 授权明细
  directory: { requestKey: string }; // 整单请求号
  reason: string; // 原因
  requestKey: string; // 直授请求号
}

// 整单的请求号属于目录变更，各授权子项复用同一请求号和原因。
function verifyKey(key: string, body: GrantPayload) {
  if (key === 'member') {
    const requestKey = body.directory.requestKey;
    expect(requestKey).toBeTruthy();
    expect(body.allocations).toHaveLength(1);
    expect(body.allocations[0].requestKey).toBe(requestKey);
    expect(body.allocations[0].reason === body.reason).toBe(true);
    return requestKey;
  }
  expect(body.requestKey).toBeTruthy();
  return body.requestKey;
}

// 先验证两种 501 均零请求，再分别预览 500，第二笔确认。
async function boundaries(
  page: Page,
  key: string,
  counts: ReturnType<typeof watchWrites>,
) {
  const id = key === 'member' ? 'user' : 'direct';
  const reason = control(page, `${id}-reason`);
  await reason.focus();
  for (const char of ['a', '😀']) {
    await replace(reason, char.repeat(501));
    await control(page, key === 'directory' ? 'save' : `${key}-preview`).press(
      'Enter',
    );
    await expect(reason).toBeFocused();
    await expect(control(page, `${id}-issue`)).toBeVisible();
    expect(counts).toEqual({ apply: 0, preview: 0 });
  }
  await evidence('invalid', { key, ...counts });
  await legal(page, key, 'a', false);
  expect(counts).toEqual({ apply: 0, preview: 1 });
  await legal(page, key, '😀', true);
  expect(counts).toEqual({ apply: 1, preview: 2 });
}

// 合法整单保留原文，直授去除首尾空白；预览与确认请求键相同。
async function legal(page: Page, key: string, char: string, apply: boolean) {
  const id = key === 'member' ? 'user' : 'direct';
  const reason = control(page, `${id}-reason`);
  const value = char.repeat(500);
  await reason.focus();
  await replace(reason, key === 'member' ? value : `\u0085${value} `);
  const request = await submit(page, key, value);
  await expect(control(page, `${id}-impact`)).toBeVisible();
  if (!apply) {
    await control(page, `${id}-back`).press('Enter');
    return;
  }
  const confirm = control(page, `${id}-confirm`);
  await confirm.focus();
  expect(await measure(confirm)).toMatchObject({ hit: true, inside: true });
  const equal = (await submit(page, key, value, true)) === request;
  await evidence('same-key', { equal, key });
  expect(equal).toBe(true);
  await expect(control(page, `${id}-impact`)).toHaveCount(0);
}

// 确认成员后显式关闭遮罩，回读授权角色。
async function checkMember(page: Page, sample: Sample) {
  const call = await manager(page, sample);
  await ceiling(call);
  await member(page, sample);
  const counts = watchWrites(page);
  await corrections(page, 'member', control(page, 'user-reason'));
  await boundaries(page, 'member', counts);
  await expect(control(page, 'member-editor')).toHaveCount(0);
  await expect(control(page, `member-business-${sample.id}`)).toHaveText(
    '调整范围',
  );
  await control(page, 'member-close').click();
  await expect(control(page, 'role-members')).toHaveCount(0);
  const saved = await call(`${editor}?userId=${sample.id}`);
  expect(saved.assignments).toMatchObject([{ roleId: 5 }]);
  await evidence('member-readback', { userId: sample.id, ...counts });
  await checkUserEdit(page, sample);
}

// 从用户编辑入口重读已生效的分配。仅在本地打开撤销草稿，取消必须零写。
async function checkUserEdit(page: Page, sample: Sample) {
  await openDirectory(page, '用户管理');
  const { id } = await filterUser(page, sample.name);
  expect(Number(id)).toBe(sample.id);
  const edit = await action(page, id, 'edit');
  await edit.press('Enter');
  const counts = watchWrites(page);
  await control(page, 'scope-revoke').click();
  await corrections(page, 'directory', control(page, 'user-reason'));
  await choose(page, 'user-scope-role');
  await expect(control(page, 'user-reason')).toHaveValue('修正');
  await control(page, 'cancel').click();
  // 合并后，未提交的独立授权事由需明确放弃。继续后仍保留原文和校验。
  await expect(control(page, 'drawer-continue')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(control(page, 'user-reason')).toHaveValue('修正');
  await control(page, 'cancel').click();
  await control(page, 'drawer-discard-confirm').click();
  await expect(control(page, 'directory-actions')).toHaveCount(0);
  expect(counts).toEqual({ apply: 0, preview: 0 });
  await evidence('directory-cancel', { userId: sample.id, ...counts });
}

// 已填原因时，Esc、关闭和取消均不得直接清场或误发预览。
async function keepDraft(page: Page, counts: ReturnType<typeof watchWrites>) {
  const reason = control(page, 'direct-reason');
  const proceed = control(page, 'grant-continue');
  await expect(reason).toHaveValue('修正');
  await reason.press('Escape');
  await expect(proceed).toBeFocused();
  await proceed.press('Escape');
  await expect(reason).toBeFocused();
  for (const button of [
    page.locator('.ant-drawer-close:visible'),
    control(page, 'direct-dismiss'),
  ]) {
    await button.click();
    await expect(proceed).toBeFocused();
    await proceed.press('Enter');
    await expect(button).toBeFocused();
    await expect(reason).toHaveValue('修正');
  }
  expect(counts).toEqual({ apply: 0, preview: 0 });
  await evidence('draft-retained', { ...counts });
}

// 重新独立登录从首页进入直授，真实回读原因和记录。
async function checkDirect(page: Page, sample: Sample) {
  await signIn(page, sample);
  await openDirect(page, sample);
  const counts = watchWrites(page);
  await corrections(page, 'direct', control(page, 'direct-reason'));
  await choose(page, 'direct-object');
  await keepDraft(page, counts);
  await boundaries(page, 'direct', counts);
  await expect(control(page, 'direct-record')).toContainText('😀'.repeat(500));
  await expect(control(page, 'direct-reason')).toBeVisible();
  await evidence('direct-readback', { userId: sample.id, ...counts });
  await discardDraft(page, sample, counts);
}

// 放弃后重开无残留，不再生成第二次确认。
async function discardDraft(
  page: Page,
  sample: Sample,
  counts: ReturnType<typeof watchWrites>,
) {
  const reason = control(page, 'direct-reason');
  await reason.focus();
  await replace(reason, '待放弃');
  await control(page, 'direct-dismiss').press('Enter');
  await control(page, 'grant-discard').press('Enter');
  await expect(control(page, 'access-drawer')).toHaveCount(0);
  const origin = await action(page, String(sample.id), 'access-detail');
  await expect(origin).toBeFocused();
  await origin.press('Enter');
  await expect(reason).toHaveValue('');
  await page.locator('.ant-drawer-close:visible').click();
  await expect(control(page, 'access-drawer')).toHaveCount(0);
  expect(counts).toEqual({ apply: 1, preview: 2 });
  await evidence('discarded', { ...counts });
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
  timezoneId: 'Asia/Shanghai',
  trace: 'off',
});
test.setTimeout(180_000);

// 分离四条路径，单个用例失败不掩盖其他入口。
for (const sample of viewports) {
  for (const position of [true, false]) {
    test(`01-07a ${position ? '岗位' : '用户'} ${sample.width}`, async ({
      page,
    }) => {
      await signIn(page, sample);
      await checkList(page, position);
    });
  }
  test(`01-07b 成员 ${sample.width}`, async ({ page }) =>
    checkMember(page, sample));
  test(`01-07b 直授 ${sample.width}`, async ({ page }) =>
    checkDirect(page, sample));
}
