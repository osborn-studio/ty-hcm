import { reactive } from 'vue';

// 短码允许页。接口用替身，页面、组件和文案都是真的。
import { flushPromises, mount } from '@vue/test-utils';
import { Checkbox, Radio, Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { holdVisit, takeVisit } from '#/stores/agent/visit';

import LoginPage from '../login.vue';

const api = vi.hoisted(() => ({
  DecideAgentLogin: vi.fn(),
  ReadAgentLogin: vi.fn(),
}));
// 路由只留两个动作：同一页换了新网址、打开「AI 工具」页。
const nav = vi.hoisted(() => ({ push: vi.fn(), update: () => {} }));
const user = vi.hoisted(() => ({ store: {} as { userInfo: unknown } }));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/api/composables/agent', () => ({ agentAccess: api }));
vi.mock('@vben/common-ui', () => ({ Page: { template: '<i><slot /></i>' } }));
vi.mock('@vben/stores', () => ({ useUserStore: () => user.store }));
vi.mock('vue-router', () => ({
  onBeforeRouteUpdate: (next: () => void) => {
    nav.update = next;
  },
  useRouter: () => nav,
}));

const code = 'BCDF-GHJL';
const since = new Date(2027, 0, 1, 9, 0); // 按本机时区构造
const books = [
  {
    bookId: '11',
    name: '模拟一账套',
    scopes: ['todo:self', 'org:read', 'position:read'],
  },
  { bookId: '22', name: '模拟二账套', scopes: ['todo:self'] },
];
// 服务器返回的登录申请，都是虚构的。
const request = {
  books,
  channel: 'cli',
  deviceName: '模拟电脑',
  expiresAt: new Date(since.getTime() + 600_000).toISOString(),
  profile: true,
  startedAt: since.toISOString(),
};
const logs = ['error', 'info', 'log', 'warn'] as const; // 日志的四种写法
let view: ReturnType<typeof mount>;

beforeEach(() => {
  vi.useFakeTimers({
    now: since,
    toFake: ['Date', 'setInterval', 'clearInterval'],
  });
  vi.resetAllMocks();
  for (const way of logs) vi.spyOn(console, way).mockImplementation(() => {});
  localStorage.clear();
  sessionStorage.clear();
  takeVisit();
  // 每条用例都从同一个人、同一份申请开始。
  user.store = reactive({ userInfo: { id: 7, realname: '模拟员工己' } });
  api.ReadAgentLogin.mockResolvedValue(request);
  api.DecideAgentLogin.mockResolvedValue({ decision: 'ALLOW' });
});
afterEach(() => {
  view.unmount();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

/** 从短码网址打开页面。 */
async function show(from?: string) {
  if (from !== undefined) holdVisit(from);
  view = mount(LoginPage, { attachTo: document.body });
  await flushPromises();
}
/** 按文字找按钮，忽略组件在两个汉字之间加的空格。 */
function button(text: string) {
  return view
    .findAll('button')
    .find((item) => item.text().replaceAll(' ', '') === text);
}
/** 按钮能不能点。 */
const enabled = (text: string) =>
  button(text) !== undefined &&
  button(text)?.attributes('disabled') === undefined;
/** 点按钮，等页面更新。 */
async function press(text: string) {
  await button(text)?.trigger('click');
  await flushPromises();
}
/** 输入框里现在的内容。 */
const typed = () => (view.get('input').element as HTMLInputElement).value;
/** 打开页面并查看短码。 */
async function review() {
  await show(code);
  await view.get('input').trigger('keydown', { keyCode: 13 });
  await flushPromises();
}
/** 勾选或取消一项。 */
async function tick(scope: string, on = true) {
  const box = view
    .findAllComponents(Checkbox)
    .find((item) => item.props('value') === scope);
  await box?.get('input').setValue(on);
}
/** 选账套。 */
async function pick(bookId: string) {
  view.getComponent(Select).vm.$emit('update:value', bookId);
  await flushPromises();
}
/** 页面列出的各项，以及现在能不能勾。 */
const rows = () =>
  view
    .findAllComponents(Checkbox)
    .map((item) => [item.props('value'), !item.props('disabled')]);
/** 第几次提交的内容。 */
const sent = (index = 0) => api.DecideAgentLogin.mock.calls[index]?.[0];

it('短码填进输入框，不自动查，也不自动允许', async () => {
  await show(code);
  expect(typed()).toBe(code);
  expect(view.text()).toContain('当前账号：模拟员工己');
  expect(api.ReadAgentLogin).not.toHaveBeenCalled();
  expect(api.DecideAgentLogin).not.toHaveBeenCalled();
  expect(button('允许')).toBeUndefined();
});

// 输错会计次数，不完整的不发出去。
it('短码不完整时不能点「查看」，按回车也不发', async () => {
  await show();
  expect(typed()).toBe('');
  expect(enabled('查看')).toBe(false);
  await view.get('input').setValue('bcdf');
  await view.get('input').trigger('keydown', { keyCode: 13 });
  expect(api.ReadAgentLogin).not.toHaveBeenCalled();
  // 小写、没有横线也认。
  await view.get('input').setValue('bcdf ghjl');
  await view.get('input').trigger('keydown', { keyCode: 13 });
  expect(api.ReadAgentLogin.mock.calls).toEqual([[{ userCode: code }]]);
});

// 本人靠这些内容判断是不是自己发起的。
it('查看后显示电脑名字、来源、发起时间、剩余时间和两句提醒', async () => {
  await review();
  const text = view.text();
  for (const part of [
    '模拟电脑',
    '对方自报',
    '命令行',
    '2027-01-01 09:00',
    '10 分 0 秒',
    '只允许你自己刚刚发起的登录',
    'AI 工具读取的内容会发送给该工具的模型提供商',
  ])
    expect(text).toContain(part);
  // 焦点移到结果标题，读屏和键盘都从这里继续。
  expect(document.activeElement?.textContent).toContain('核对这台电脑');
  expect(api.DecideAgentLogin).not.toHaveBeenCalled();
});

it('剩余时间每秒更新，到时间也不替服务器下结论', async () => {
  await review();
  await vi.advanceTimersByTimeAsync(5000);
  expect(view.text()).toContain('9 分 55 秒');
  await vi.advanceTimersByTimeAsync(600_000);
  expect(view.text()).toContain('可能已经过期');
  // 这台设备的时间可能不准，以服务器为准。
  expect(enabled('允许')).toBe(true);
});

// 名字由发起的那台电脑填写，可能是任何内容。
it('电脑名字只当纯文字', async () => {
  const deviceName = '<img src=x onerror=alert(1)>\u202E系统管理员';
  api.ReadAgentLogin.mockResolvedValue({ ...request, deviceName });
  await review();
  expect(view.find('img').exists()).toBe(false);
  expect(view.get('bdi').text()).toBe('<img src=x onerror=alert(1)>系统管理员');
});

it('默认只勾本人资料、30 天，不带账套', async () => {
  await review();
  // 有两个账套，没有选之前另外三项不能勾。
  expect(rows()).toEqual([
    ['profile:self', true],
    ['todo:self', false],
    ['org:read', false],
    ['position:read', false],
  ]);
  // 默认选择原样提交，不多带一项。
  await press('允许');
  expect(sent()).toMatchObject({
    bookId: undefined,
    days: 30,
    decision: 'ALLOW',
    scopes: ['profile:self'],
    userCode: code,
  });
  expect(sent().requestKey).toMatch(/^[\da-f-]{36}$/);
});

// 没有账套就没有另外三项可读。
it('没有账套权限的人不显示另外三项和账套', async () => {
  api.ReadAgentLogin.mockResolvedValue({ ...request, books: [] });
  await review();
  expect(rows()).toEqual([['profile:self', true]]);
  expect(view.findComponent(Select).exists()).toBe(false);
  expect(enabled('允许')).toBe(true);
});

// 没有档案，又进不去任何账套。
it('一项都没有时说明，只能拒绝', async () => {
  api.ReadAgentLogin.mockResolvedValue({
    ...request,
    books: [],
    profile: false,
  });
  await review();
  expect(view.text()).toContain('你现在没有可以给 AI 工具读的内容');
  expect(view.text()).not.toContain('正式入职后才能用');
  expect(enabled('允许')).toBe(false);
  expect(enabled('拒绝')).toBe(true);
});

// 取消了什么要说出来，不能悄悄少一项。
it('换账套时取消新账套没有的项，并说出是哪几项', async () => {
  await review();
  await pick('11');
  for (const scope of ['todo:self', 'org:read', 'position:read'])
    await tick(scope);
  expect(view.text()).not.toContain('已取消');
  await pick('22');
  expect(view.get('[role="status"]').text()).toContain('已取消：组织、岗位');
  // 取消的项不能再勾。
  expect(rows().slice(2)).toEqual([
    ['org:read', false],
    ['position:read', false],
  ]);
  await press('允许');
  expect(sent()).toMatchObject({
    bookId: '22',
    scopes: ['profile:self', 'todo:self'],
  });
});

// 至少一项，才有东西可以允许。
it('一项都没勾时不能允许，天数按本人选的提交', async () => {
  await review();
  await tick('profile:self', false);
  expect(enabled('允许')).toBe(false);
  expect(view.text()).toContain('至少选一项');
  await tick('profile:self');
  // 换成 7 天。
  view.getComponent(Radio.Group).vm.$emit('update:value', 7);
  await press('允许');
  expect(sent()).toMatchObject({ days: 7, scopes: ['profile:self'] });
});

// 办完以后，页面上找不到短码。
it('允许后告诉本人回到终端，页面不再留短码', async () => {
  await review();
  await press('允许');
  expect(view.text()).toContain('请回到终端，登录会自动完成');
  expect(document.activeElement?.textContent).toContain('已允许');
  expect(view.html()).not.toContain('BCDF');
});

// 拒绝时不告诉服务器选了什么。
it('拒绝时不带任何选择，说明这次登录不会成功', async () => {
  api.DecideAgentLogin.mockResolvedValue({ decision: 'DENY' });
  await review();
  await press('拒绝');
  expect(sent()).toMatchObject({
    days: undefined,
    decision: 'DENY',
    scopes: undefined,
    userCode: code,
  });
  expect(view.text()).toContain('这次登录不会成功');
});

// 说明各不相同，但短码都要留着让本人改。
it.each([
  [{ code: 404, reason: 'AGENT_CODE_INVALID' }, '短码不对或已过期'],
  [{ code: 429, reason: 'AGENT_CODE_LIMITED', retryAfter: '540' }, '9 分钟后'],
  [{ code: 503, reason: 'AGENT_DISABLED' }, '系统管理员'],
  [{ code: 403, reason: 'AGENT_ENTRY_ONLY' }, '正式入职后才能用'],
  [undefined, '连不上系统'],
])('查看时返回 %j，说明「%s」，可以改了再查', async (error, text) => {
  api.ReadAgentLogin.mockRejectedValueOnce(error);
  await review();
  expect(view.get('[role="alert"]').text()).toContain(text);
  expect(typed()).toBe(code);
  // 再查一次成功后，旧的说明不留下。
  await press('查看');
  expect(view.find('[role="alert"]').exists()).toBe(false);
  expect(view.text()).toContain('模拟电脑');
});

// 第一次还没有返回时再点。
it('重复点「允许」只提交一次', async () => {
  let done: (value: object) => void = () => {};
  api.DecideAgentLogin.mockReturnValue(
    new Promise((resolve) => {
      done = resolve;
    }),
  );
  await review();
  await button('允许')?.trigger('click');
  await button('允许')?.trigger('click');
  // 提交中也不能改成拒绝。
  await button('拒绝')?.trigger('click');
  done({ decision: 'ALLOW' });
  await flushPromises();
  expect(api.DecideAgentLogin).toHaveBeenCalledOnce();
});

it.each([undefined, { code: 502 }, { code: 500 }])(
  // 不知道服务器办没办，不能让本人改了内容再提交。
  '提交结果不明（%j）时锁住选项，用同一个编号重试',
  async (error) => {
    api.DecideAgentLogin.mockRejectedValueOnce(error);
    await review();
    await press('允许');
    expect(view.text()).toContain('请再点一次「允许」');
    expect(rows().every(([, on]) => !on)).toBe(true);
    expect(enabled('拒绝')).toBe(false);
    // 同样内容再提交一次。
    await press('允许');
    expect(sent(1)).toEqual(sent(0));
    expect(view.text()).toContain('已允许');
  },
);

// 第一次其实办成了，也可能没有。
it('重试后短码已失效时，要本人去「AI 工具」页核对', async () => {
  api.DecideAgentLogin.mockRejectedValueOnce(undefined);
  api.DecideAgentLogin.mockRejectedValueOnce({
    code: 404,
    reason: 'AGENT_CODE_INVALID',
  });
  await review();
  await press('允许');
  await press('允许');
  expect(view.get('[role="alert"]').text()).toContain('不确定');
  await press('打开「AI工具」页');
  expect(nav.push).toHaveBeenCalledWith('/app/ai-tools');
});

// 明确没有办成，改了再交就是新的一次。
it('明确拒绝后可以改了再提交，换新的编号', async () => {
  api.DecideAgentLogin.mockRejectedValueOnce({
    code: 409,
    reason: 'AGENT_TOKEN_LIMIT',
  });
  await review();
  await press('允许');
  expect(view.get('[role="alert"]').text()).toContain('已经有 5 台');
  expect(button('打开「AI工具」页')).toBeDefined();
  // 没有锁住，换成 7 天再提交。
  view.getComponent(Radio.Group).vm.$emit('update:value', 7);
  await press('允许');
  expect(sent(1).days).toBe(7);
  expect(sent(1).requestKey).not.toBe(sent(0).requestKey);
});

it('编号和内容对不上时，要重新确认一次，再点就换新的编号', async () => {
  api.DecideAgentLogin.mockRejectedValueOnce({
    code: 409,
    reason: 'AGENT_REQUEST_CONFLICT',
  });
  await review();
  await press('允许');
  expect(view.get('[role="alert"]').text()).toContain('内容已变化');
  // 选项没有锁住，也没有自动重试。
  expect(rows()[0]).toEqual(['profile:self', true]);
  expect(api.DecideAgentLogin).toHaveBeenCalledOnce();
  await press('允许');
  expect(sent(1).requestKey).not.toBe(sent(0).requestKey);
  expect(view.text()).toContain('已允许');
});

// 查看以后权限变了，看到的选项已经不对。
it.each(['AGENT_SCOPE_CHANGED', 'AGENT_CODE_INVALID'])(
  '允许时返回 %s，回到输入短码，重新查看',
  async (reason) => {
    api.DecideAgentLogin.mockRejectedValueOnce({ code: 409, reason });
    await review();
    await press('允许');
    expect(typed()).toBe(code);
    expect(button('允许')).toBeUndefined();
    expect(view.find('[role="alert"]').exists()).toBe(true);
  },
);

// 上一次的勾选不能带到下一台电脑。
it('换一个短码时，上一次的选择不留下', async () => {
  await review();
  await pick('11');
  await tick('org:read');
  await press('换一个短码');
  expect(typed()).toBe('');
  await view.get('input').setValue(code);
  await press('查看');
  await press('允许');
  expect(sent()).toMatchObject({ scopes: ['profile:self'] });
});

// 共用电脑时，下一个人看不到上一个人的内容。
it('换账号登录后，不留上一个人的短码和选择', async () => {
  await review();
  await tick('profile:self', false);
  user.store.userInfo = { id: 8, realname: '模拟员工庚' };
  await flushPromises();
  expect(typed()).toBe('');
  expect(view.text()).not.toContain('模拟电脑');
  expect(view.text()).toContain('当前账号：模拟员工庚');
});

// 上一个人的查询晚到，也不能显示给下一个人。
it('换账号后迟到的结果作废', async () => {
  let done: (value: object) => void = () => {};
  api.ReadAgentLogin.mockReturnValue(
    new Promise((resolve) => {
      done = resolve;
    }),
  );
  // 结果还没回来就换了人。
  await review();
  user.store.userInfo = { id: 8 };
  await flushPromises();
  done(request);
  await flushPromises();
  expect(view.text()).not.toContain('模拟电脑');
  expect(enabled('查看')).toBe(false);
});

// 地址变了，但页面没有重新加载。
it('页面开着时又打开新网址，换成新短码', async () => {
  await review();
  holdVisit('MNPQ-RSTV');
  nav.update();
  await flushPromises();
  expect(typed()).toBe('MNPQ-RSTV');
  expect(button('允许')).toBeUndefined();
});

// 每次失败，服务器原文里都带着短码。
it('短码不进日志和存储', async () => {
  api.ReadAgentLogin.mockRejectedValueOnce({ code: 404, message: code });
  api.DecideAgentLogin.mockRejectedValueOnce({ code: 500, message: code });
  await review();
  await press('查看');
  await press('允许');
  await press('允许');
  // 有日志，但只写原因码。
  const written = logs.flatMap((way) => vi.mocked(console[way]).mock.calls);
  expect(written.length).toBeGreaterThan(0);
  expect(JSON.stringify(written)).not.toContain('BCDF');
  expect(localStorage.length + sessionStorage.length).toBe(0);
});
