// 飞书登录的完整流程。接口、飞书脚本和路由用替身，核对先后顺序和停下的位置。
// 先引测试工具，再引被测模块。
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { keepAttempt } from '../attempt';
import { autoHeld, claimAuto, holdAuto } from '../auto-login';
import { useFeishuFlow } from '../login-flow';
import { FeishuStop } from '../notice';

// 后端接口和飞书脚本的替身。
const api = vi.hoisted(() => ({
  app: vi.fn(),
  begin: vi.fn(),
  bind: vi.fn(),
  code: vi.fn(),
  login: vi.fn(),
  owner: vi.fn(),
  revoke: vi.fn(),
  sdk: vi.fn(),
}));
const auth = vi.hoisted(() => ({
  enterFeishu: vi.fn(),
  leaveRevoked: vi.fn(),
  logout: vi.fn(),
  renewIfStale: vi.fn(),
}));
// 当前登录和当前页面由用例设定。
const session = vi.hoisted(() => ({
  access: { accessToken: null as null | string },
  nav: {
    currentRoute: { value: { path: '/auth/feishu' } },
    replace: vi.fn(),
  },
}));
// 以下替换外部依赖，流程本身用真实代码。
vi.mock('#/api/composables/feishu', () => ({
  feishuLogin: {
    BeginFeishu: api.begin,
    BindFeishu: api.bind,
    LoginFeishu: api.login,
  },
  readFeishuApp: api.app,
  revokeSession: api.revoke,
  sessionOwner: api.owner,
}));
vi.mock('../client-code', () => ({ loadSdk: api.sdk, requestCode: api.code }));
// 路由和登录仓库由用例设定。
vi.mock('#/router', () => ({ router: session.nav }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => session.access,
  useUserStore: () => ({ userInfo: null }),
}));
vi.mock('#/stores/password', () => ({ encryptPassword: () => 'cipher' }));
vi.mock('../../authentication.store', () => ({ useAuthStore: () => auth }));

// 各用例共用一份状态，与页面相同。
const flow = useFeishuFlow();
const tokens = { access_token: 'token-a' };
const assign = vi.fn();
const login = { path: '/auth/login', query: {} };

// 每条从没有登录、没有记录开始。
beforeEach(() => {
  vi.resetAllMocks();
  sessionStorage.clear();
  localStorage.clear();
  flow.cancel();
  flow.notice.value = undefined;
  session.access.accessToken = null;
  session.nav.currentRoute.value = { path: '/auth/feishu' };
  // 进入业务页面后，当前页不再是处理页。
  auth.enterFeishu.mockImplementation(async () => {
    session.nav.currentRoute.value = { path: '/app/workbench' };
  });
  session.nav.replace.mockImplementation(async (to: unknown) => {
    session.nav.currentRoute.value = { path: String(to) };
  });
  api.app.mockResolvedValue('app-1');
  api.begin.mockResolvedValue({ state: 's-1' });
  api.code.mockResolvedValue('c-1');
  // 设备上原来的登录默认有效。
  api.owner.mockResolvedValue(1);
  api.revoke.mockResolvedValue(undefined);
  vi.spyOn(window.location, 'assign').mockImplementation(assign);
});
afterEach(() => vi.restoreAllMocks());

/** 在飞书里打开。 */
const open = (auto = false, target?: string) =>
  flow.land({ auto, kind: 'entry', target });
/** 浏览器授权回来。 */
const back = (state = 's-1', denied = false) =>
  flow.land({ code: denied ? '' : 'c-9', denied, kind: 'callback', state });

it('浏览器方式只发摘要，原文留在本标签页，再跳到授权页', async () => {
  const authorizeUrl = 'https://auth.example.test/authorize?state=s-1';
  api.begin.mockResolvedValue({ authorizeUrl, state: 's-1' });
  await flow.startBrowser('/app/personnel');
  const sent = api.begin.mock.calls[0]?.[0];
  expect(sent).toMatchObject({ mode: 'BROWSER' });
  expect(sent.codeChallenge).toMatch(/^[\w-]{43}$/);
  // 请求里只有摘要，没有原文。
  const saved = JSON.parse(
    sessionStorage.getItem(sessionStorage.key(0) ?? '') ?? '',
  );
  expect(saved).toMatchObject({ state: 's-1', target: '/app/personnel' });
  expect(JSON.stringify(sent)).not.toContain(saved.verifier);
  expect(assign).toHaveBeenCalledWith(authorizeUrl);
  expect(JSON.stringify(localStorage)).not.toContain(saved.verifier);
});

// 地址来自服务器，也不能直接相信。
it.each(['javascript:alert(1)', 'http://auth.example.test', undefined])(
  '授权地址是 %s 时不跳转',
  async (authorizeUrl) => {
    api.begin.mockResolvedValue({ authorizeUrl, state: 's-1' });
    await flow.startBrowser();
    expect(assign).not.toHaveBeenCalled();
    expect(flow.notice.value?.reason).toBe('UNKNOWN');
    expect(sessionStorage.length).toBe(0);
  },
);

it('返回里没有校验值时不跳转', async () => {
  const authorizeUrl = 'https://auth.example.test/authorize';
  api.begin.mockResolvedValue({ authorizeUrl });
  await flow.startBrowser();
  // 没有校验值，回来时就无法确认是不是本人发起的。
  expect(assign).not.toHaveBeenCalled();
  expect(sessionStorage.length).toBe(0);
});

// 失败后按钮要能再点。
it('开始失败时留在登录页说明，口令仍可用', async () => {
  api.begin.mockRejectedValue({ reason: 'FEISHU_BUSY' });
  await flow.startBrowser();
  expect(flow.notice.value?.reason).toBe('FEISHU_BUSY');
  expect(flow.phase.value).toBe('idle');
});

it('校验值相符时带原文登录，回到原来的页面', async () => {
  keepAttempt({ state: 's-1', target: '/app/personnel', verifier: 'v-1' });
  // 服务器确认后返回令牌。
  api.login.mockResolvedValue({ outcome: 'SIGNED_IN', tokens });
  await back();
  expect(api.login).toHaveBeenCalledOnce();
  expect(api.login).toHaveBeenCalledWith({
    code: 'c-9',
    codeVerifier: 'v-1',
    state: 's-1',
  });
  expect(auth.enterFeishu).toHaveBeenCalledWith(tokens, {
    target: '/app/personnel',
  });
  // 原文用完即删。
  expect(sessionStorage.getItem('feishu-attempt')).toBeNull();
  expect(JSON.stringify(sessionStorage)).not.toContain('v-1');
});

// 换了标签页、重复打开都属于这种情况。
it.each(['s-2', ''])('校验值是 %j 时不发请求', async (state) => {
  keepAttempt({ state: 's-1', verifier: 'v-1' });
  await back(state);
  expect(api.login).not.toHaveBeenCalled();
  expect(flow.notice.value?.reason).toBe('FEISHU_STATE_INVALID');
  expect(session.nav.replace).toHaveBeenCalledWith(login);
  expect(JSON.stringify(sessionStorage)).not.toContain('v-1');
});

it('别人做好的登录链接不能换掉现有登录', async () => {
  session.access.accessToken = 'token-mine';
  await back('s-evil');
  expect(api.login).not.toHaveBeenCalled();
  // 不自动进入，也不退出，由本人选择。
  expect(flow.phase.value).toBe('held');
  expect(session.nav.replace).not.toHaveBeenCalled();
  expect(auth.logout).not.toHaveBeenCalled();
});

// 管理员发了重置凭据、账号停用、在别处改了密码，原来的登录都已经失效。
it('设备上的登录已经失效时，直接去登录页说明原因', async () => {
  session.access.accessToken = 'token-old';
  auth.leaveRevoked.mockImplementation(async () => {
    session.access.accessToken = null;
  });
  api.owner.mockRejectedValue({ code: 401, reason: 'SESSION_INVALID' });
  api.login.mockRejectedValue({ reason: 'FEISHU_ACCOUNT_UNAVAILABLE' });
  await open();
  expect(api.owner).toHaveBeenCalledWith('token-old');
  // 先清掉失效的登录，登录页才显示得出来。
  expect(session.access.accessToken).toBeNull();
  expect(flow.phase.value).toBe('idle');
  expect(session.nav.replace).toHaveBeenCalledWith(login);
  expect(flow.notice.value?.reason).toBe('FEISHU_ACCOUNT_UNAVAILABLE');
});

it('查不出设备上的登录是否有效时，仍由本人选', async () => {
  session.access.accessToken = 'token-mine';
  api.owner.mockRejectedValue({ code: 'ERR_NETWORK' });
  api.login.mockRejectedValue({ code: 'ERR_NETWORK' });
  await open();
  expect(flow.phase.value).toBe('held');
  expect(auth.leaveRevoked).not.toHaveBeenCalled();
});

it('核对时本人已经改用口令，不再打断', async () => {
  session.access.accessToken = 'token-mine';
  let answer: (id: number) => void = () => {};
  api.owner.mockReturnValue(new Promise((resolve) => (answer = resolve)));
  api.login.mockRejectedValue({ reason: 'FEISHU_BUSY' });
  const running = open();
  await vi.waitFor(() => expect(api.owner).toHaveBeenCalled());
  await flow.leave();
  answer(1);
  await running;
  expect(flow.phase.value).toBe('idle');
});

it('在授权页点拒绝，回登录页说明已取消', async () => {
  keepAttempt({ state: 's-1', target: '/app/x', verifier: 'v-1' });
  await back('s-1', true);
  expect(api.login).not.toHaveBeenCalled();
  expect(flow.notice.value?.reason).toBe('CANCELLED');
  // 改用口令登录后仍能回到原来的页面。
  expect(session.nav.replace).toHaveBeenCalledWith({
    path: '/auth/login',
    query: { redirect: encodeURIComponent('/app/x') },
  });
});

it('在飞书里打开：先续期，再加载脚本、取校验值和登录码', async () => {
  holdAuto();
  api.login.mockResolvedValue({ outcome: 'SIGNED_IN', tokens });
  await open(false, '/app/personnel');
  expect(api.begin).toHaveBeenCalledWith({ mode: 'CLIENT' });
  expect(api.code).toHaveBeenCalledWith('app-1');
  // 客户端方式没有原文，不能带。
  expect(api.login).toHaveBeenCalledWith({ code: 'c-1', state: 's-1' });
  const order = [auth.renewIfStale, api.sdk, api.begin, api.code, api.login];
  const calls = order.map((fn) => fn.mock.invocationCallOrder[0] ?? 0);
  expect(calls).toEqual(calls.toSorted((a, b) => a - b));
  expect(autoHeld()).toBe(false);
});

// 同一个人再次打开应用。
it('返回 KEPT 时沿用原令牌，直接进入页面', async () => {
  session.access.accessToken = 'token-mine';
  api.login.mockResolvedValue({ outcome: 'KEPT' });
  await open(false, '/app/personnel');
  expect(auth.enterFeishu).not.toHaveBeenCalled();
  expect(session.access.accessToken).toBe('token-mine');
  expect(session.nav.replace).toHaveBeenCalledWith('/app/personnel');
});

it('没有开启时不加载飞书脚本', async () => {
  api.app.mockResolvedValue(undefined);
  await open();
  expect(api.sdk).not.toHaveBeenCalled();
  expect(flow.notice.value?.reason).toBe('FEISHU_DISABLED');
});

// 没有飞书脚本就取不到登录码。
it('脚本加载失败时回登录页，用口令登录', async () => {
  api.sdk.mockRejectedValue(new FeishuStop('SCRIPT_FAILED'));
  await open();
  expect(flow.notice.value?.reason).toBe('SCRIPT_FAILED');
  expect(session.nav.replace).toHaveBeenCalledWith(login);
});

// 本人看授权提示的时间可能超过有效期。
it('登录码过期时重取一次，再过期就停下', async () => {
  const expired = { code: 403, reason: 'FEISHU_CODE_EXPIRED' };
  api.login
    .mockRejectedValueOnce(expired)
    .mockResolvedValue({ outcome: 'SIGNED_IN', tokens });
  await open();
  // 校验值只能用一次，重取时要重新开始。
  expect(api.begin).toHaveBeenCalledTimes(2);
  expect(auth.enterFeishu).toHaveBeenCalledOnce();
  api.login.mockReset().mockRejectedValue(expired);
  await open();
  expect(api.login).toHaveBeenCalledTimes(2);
  expect(flow.notice.value?.reason).toBe('FEISHU_CODE_EXPIRED');
});

// 重试也不会有不同的结果。
it('其他拒绝不重试，也不再自动登录', async () => {
  api.login.mockRejectedValue({ reason: 'FEISHU_TENANT_MISMATCH' });
  await open();
  expect(api.login).toHaveBeenCalledOnce();
  expect(flow.page.value).toBeUndefined();
  expect(claimAuto()).toBe(false);
});

// 防止失效和登录来回循环。
it('自动登录成功后马上又失效，不再自动试', async () => {
  expect(claimAuto()).toBe(true);
  api.login.mockResolvedValue({ outcome: 'SIGNED_IN', tokens });
  await open(true);
  expect(claimAuto()).toBe(false);
});

// 令牌已写入，但没有离开处理页。
it('进入页面失败时说明，不停在处理中', async () => {
  auth.enterFeishu.mockImplementation(async () => {
    session.access.accessToken = 'token-a';
  });
  api.login.mockResolvedValue({ outcome: 'SIGNED_IN', tokens });
  await open();
  expect(flow.notice.value?.reason).toBe('SIGN_IN_FAILED');
  expect(flow.phase.value).toBe('held');
});

// 本人已经选了别的方式，不能再被换掉。
it('处理中改用口令，迟到的结果作废并退掉', async () => {
  let answer: (value: object) => void = () => {};
  api.login.mockReturnValue(
    new Promise((resolve) => {
      answer = resolve;
    }),
  );
  // 停在等服务器返回的时候。
  const running = open();
  await vi.waitFor(() => expect(api.login).toHaveBeenCalled());
  await flow.leave();
  answer({ outcome: 'SIGNED_IN', tokens });
  await running;
  expect(auth.enterFeishu).not.toHaveBeenCalled();
  expect(api.revoke).toHaveBeenCalledWith('token-a');
});

/** 进到绑定页。 */
async function unbound() {
  const bindPage = { attempts: 5, displayName: '示例甲', ticket: 't-1' };
  api.login.mockResolvedValue({ bindPage, outcome: 'BIND_REQUIRED' });
  await open(false, '/app/personnel');
}
const form = { password: 'typed', username: 'sample' };

// 绑定凭据等同一次登录机会。
it('没有绑定时显示绑定页，凭据不进地址和存储', async () => {
  await unbound();
  expect(flow.phase.value).toBe('bind');
  expect(flow.page.value?.displayName).toBe('示例甲');
  const kept = JSON.stringify([sessionStorage, localStorage]);
  expect(kept + window.location.href).not.toContain('t-1');
  expect(session.nav.replace).not.toHaveBeenCalled();
});

// 提交的是加密后的口令。
it('绑定成功后直接进入原来的页面，口令加密后提交', async () => {
  await unbound();
  api.bind.mockResolvedValue({ outcome: 'SIGNED_IN', tokens });
  await flow.bind(form);
  expect(api.bind).toHaveBeenCalledOnce();
  expect(api.bind).toHaveBeenCalledWith({
    // 提交内容只有这三项。
    password: 'cipher',
    ticket: 't-1',
    username: 'sample',
  });
  expect(auth.enterFeishu).toHaveBeenCalledWith(tokens, {
    bound: true,
    target: '/app/personnel',
  });
  expect(flow.page.value).toBeUndefined();
});

it.each(['FEISHU_BIND_REFUSED', 'FEISHU_ACCOUNT_BOUND', 'LOGIN_TOO_FREQUENT'])(
  // 凭据还有效，可以改了再试。
  '绑定返回 %s 时留在绑定页说明',
  async (reason) => {
    await unbound();
    api.bind.mockRejectedValue({ metadata: { attempts: '4' }, reason });
    await flow.bind(form);
    expect(flow.phase.value).toBe('bind');
    expect(flow.notice.value?.reason).toBe(reason);
    expect(flow.busy.value).toBe(false);
  },
);

// 凭据已经作废，留下也没有用。
it('凭据过期或次数用完时离开绑定页，要求重新开始', async () => {
  for (const error of [
    { reason: 'FEISHU_TICKET_INVALID' },
    { metadata: { attempts: '0' }, reason: 'FEISHU_BIND_REFUSED' },
  ]) {
    await unbound();
    api.bind.mockRejectedValue(error);
    await flow.bind(form);
    expect(flow.page.value).toBeUndefined();
    expect(session.nav.replace).toHaveBeenLastCalledWith(
      expect.objectContaining({ path: '/auth/login' }),
    );
  }
});

// 每次提交都会用掉一次机会。
it('连续点两次只提交一次', async () => {
  await unbound();
  api.bind.mockResolvedValue({ outcome: 'SIGNED_IN', tokens });
  // 两次点击几乎同时。
  await Promise.all([flow.bind(form), flow.bind(form)]);
  expect(api.bind).toHaveBeenCalledOnce();
});

it('整个过程的日志里没有登录码、校验值、凭据、口令和姓名', async () => {
  const logs = (['error', 'info', 'log', 'warn'] as const).map((name) =>
    vi.spyOn(console, name).mockImplementation(() => {}),
  );
  keepAttempt({ state: 's-1', verifier: 'v-1' });
  // 服务器原文里可能带着提交的内容。
  api.login.mockRejectedValue({ message: 'c-9', reason: 'NEW' });
  await back();
  await unbound();
  api.bind.mockRejectedValue({ message: 't-1 typed', reason: 'NEW' });
  await flow.bind(form);
  const text = JSON.stringify(logs.flatMap((log) => log.mock.calls));
  expect(text).not.toMatch(/c-\d|s-1|v-1|t-1|typed|cipher|示例甲|token-/);
});
