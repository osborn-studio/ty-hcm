// PRD v0.2 第 160、168 行。已选甲菜单仍在而候选持续矛盾时保持受限，不重入、不挂载业务，只可刷新或退出。
import { type Component, defineComponent, h } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({
  access: vi.fn(), // 事项区挂载
  codes: vi.fn(), // 清除菜单能力
  exit: vi.fn(), // 服务端退出
  flow: vi.fn(), // 流程区挂载
  list: vi.fn(), // 候选读取
  persist: vi.fn(),
  reset: vi.fn(), // 清除本地访问
  scopes: vi.fn(), // 本人范围区挂载
  select: vi.fn(), // 选账提交
}));

interface AccessState {
  accessToken: boolean;
  accessCodes: string[];
  accessMenus: unknown[];
  isAccessChecked: boolean;
}
const state = vi.hoisted(() => ({ access: {} as AccessState }));

// 真实工作台、选账状态、整页动作和遮蔽层保留，只替换服务边界与持久化。
vi.mock('#/api/composables/books', () => ({
  listBooks: api.list,
  openBook: vi.fn(),
  selectBook: api.select,
}));
vi.mock('#/router', () => ({
  resetRoutes: vi.fn(),
  router: { resolve: (href: string) => ({ href }) },
}));
vi.mock('#/transport/rest', () => ({ releaseBookRequests: vi.fn() }));
vi.mock('#/plugins/vue-query', () => ({ queryClient: { clear: vi.fn() } }));
vi.mock('#/api/client', () => ({
  hcmApiClient: { enterpriseAccess: {}, enterpriseWorkflow: {} },
}));
vi.mock('#/api', () => ({
  useHcmAllocations: () => ({ mine: { mutateAsync: vi.fn() } }),
}));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<div><slot /></div>' },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('@vben/utils', () => ({ findMenuByPath: () => undefined }));
vi.mock('@vben/stores', async () => {
  const { reactive } = await import('vue');
  const access = reactive({
    $hydrate: vi.fn(),
    $persist: api.persist,
    // 与真实仓库一致：重置即清空令牌与能力码，页面会据此重新计算就绪条件。
    $reset: () => {
      access.accessToken = false;
      access.accessCodes = [];
      api.reset();
    },
    accessToken: true,
    accessCodes: ['hcm:books:enabled'],
    accessMenus: [] as unknown[],
    isAccessChecked: true,
    setAccessCodes: (codes: string[]) => {
      access.accessCodes = codes;
      api.codes(codes);
    },
    setAccessMenus: (menus: unknown[]) => {
      access.accessMenus = menus;
    },
    setIsAccessChecked: (flag: boolean) => {
      access.isAccessChecked = flag;
    },
  });
  state.access = access;
  return {
    resetAllStores: vi.fn(),
    useAccessStore: () => access,
    useUserStore: () => ({ userInfo: { id: 7, realname: '测试人员' } }),
    useTabbarStore: () => ({ $persist: vi.fn(), $reset: vi.fn() }),
  };
});

const a = { id: '1', name: '甲' };
const b = { id: '2', name: '乙' };
interface Reply {
  items: (typeof a)[];
  mustReselect?: boolean;
  selectedId?: string;
}
const active: Reply = { items: [a, b], selectedId: '1' };
const missing: Reply = { items: [b] }; // 缺标志
// README 的四种矛盾输入：候选不含已选甲，服务却未明确撤回原选择。
const contradictions: Reply[] = [
  missing,
  { items: [b], mustReselect: false },
  { items: [b], mustReselect: true, selectedId: '1' },
  { items: [b], selectedId: '2' },
];

// 业务三区只记录挂载，不请求业务数据。
function region(name: string, mounted: () => void) {
  return defineComponent({
    name,
    setup() {
      mounted();
      return () => h('section', { 'data-testid': name });
    },
  });
}
const stubs = {
  MyAccess: region('MyAccess', api.access),
  PersonalScopes: region('HcmPersonalScopes', api.scopes),
  RouterLink: true,
  WorkflowDesk: region('WorkflowDesk', api.flow),
};

const views: Array<{ unmount: () => void }> = [];
const bound: Array<{
  handler: EventListenerOrEventListenerObject;
  target: EventTarget;
  type: string;
}> = [];
const spies: Array<{ mockRestore: () => void }> = [];
// 启动监听注册的计时器编号；随旧文档一并销毁。
let interval:
  | { mock: { results: Array<{ value: unknown }> }; mockRestore: () => void }
  | undefined;

// 只记录启动监听注册的跨窗口信号与计时器，整页刷新时随旧文档一并销毁。
function spySignal(target: EventTarget) {
  const add = target.addEventListener.bind(target);
  spies.push(
    vi
      .spyOn(target, 'addEventListener')
      .mockImplementation((type, handler, options) => {
        bound.push({
          handler: handler as EventListenerOrEventListenerObject,
          target,
          type,
        });
        add(type, handler, options);
      }),
  );
}
function track() {
  for (const target of [window, document]) spySignal(target);
  interval = vi.spyOn(window, 'setInterval');
}
function untrack() {
  for (const spy of spies.splice(0)) spy.mockRestore();
}
function unbind() {
  for (const { handler, target, type } of bound.splice(0))
    target.removeEventListener(type, handler);
  for (const { value } of interval?.mock.results ?? [])
    window.clearInterval(value as number);
  interval?.mockRestore();
  interval = undefined;
}

// 新文档：重新加载模块并按本次登录启动；已选甲的菜单仍在。
async function enter(selected?: string) {
  vi.resetModules();
  const { useAccessStore } = await import('@vben/stores');
  const access = useAccessStore() as unknown as AccessState;
  access.accessToken = true;
  access.accessCodes = ['hcm:books:enabled'];
  access.accessMenus = [];
  access.isAccessChecked = true;
  const bookEpoch = await start(selected);
  const { default: Workbench } = await import('../../workbench/index.vue');
  return { access, bookEpoch, open: () => openWorkbench(Workbench) };
}

// 启动本页的登录代次与跨窗口监听；已选甲时记录上次选择。
async function start(selected?: string) {
  const { bookEpoch } = await import('#/stores/book-epoch');
  bookEpoch.login();
  if (selected) {
    bookEpoch.begin();
    bookEpoch.finish(selected);
  }
  const { watchBook } = await import('#/stores/book-monitor');
  track();
  expect(await watchBook(api.exit)).toBe(true);
  untrack();
  return bookEpoch;
}

function openWorkbench(Workbench: Component) {
  const view = mount(Workbench, { global: { stubs } });
  views.push(view);
  return view;
}

// 模拟整页刷新：旧文档的监听、计时器和遮蔽层随之销毁。
function renew() {
  unbind();
  document.querySelectorAll('html > div').forEach((el) => el.remove());
  document.body.inert = false;
  document.body.style.removeProperty('display');
  document.body.style.removeProperty('visibility');
}

async function settle() {
  await flushPromises();
  await flushPromises();
}

// 直接子节点在 inert 的业务正文外；提示与两项操作沿用既有受限文案。
function controls() {
  expect(document.body.inert).toBe(true);
  expect(document.body.style.display).toBe('none');
  const panel = document.querySelector('html > div');
  expect(panel?.querySelector('[role="alert"]')?.textContent).toBe(
    '无法核实账套状态，请刷新或退出',
  );
  const buttons = panel?.querySelectorAll('button');
  expect(buttons).toHaveLength(2);
  const retry = buttons?.[0];
  const exit = buttons?.[1];
  if (!retry || !exit) throw new Error('缺少受限操作');
  expect(retry.textContent).toContain('刷新');
  expect(exit.textContent).toBe('退出登录');
  expect(exit.disabled).toBe(false);
  return { exit, panel, retry };
}

// 以矛盾候选启动文档并进入受限；期间不重入、不清菜单、不挂载业务、不选乙。
async function restricted(reply: Reply) {
  api.list.mockResolvedValue(reply);
  const { access, ...rest } = await enter('1');
  rest.open();
  await settle();
  expect(api.list).toHaveBeenCalledOnce();
  expect(window.location.reload).not.toHaveBeenCalled();
  expect(api.codes).not.toHaveBeenCalled();
  expect(access.accessCodes).toContain('hcm:books:enabled');
  expect(api.scopes).not.toHaveBeenCalled();
  expect(api.access).not.toHaveBeenCalled();
  expect(api.flow).not.toHaveBeenCalled();
  expect(api.select).not.toHaveBeenCalled();
  return { ...rest, ...controls() };
}

// 页签切换到后台再回前台。
async function visible(hidden: boolean) {
  Object.defineProperty(document, 'hidden', {
    configurable: true,
    value: hidden,
  });
  document.dispatchEvent(new Event('visibilitychange'));
  await settle();
}

// 首次编译工作台模块图在模块求值期完成，不占用钩子或用例时限；用例时限保持默认。
await import('../../workbench/index.vue');

beforeEach(() => {
  vi.resetAllMocks();
  vi.spyOn(window.location, 'reload').mockImplementation(() => {});
  Object.defineProperty(navigator, 'locks', {
    configurable: true,
    value: { request: (_: string, run: () => unknown) => run() },
  });
  api.exit.mockResolvedValue({});
  api.select.mockResolvedValue({});
});

afterEach(() => {
  for (const view of views.splice(0)) view.unmount();
  unbind();
  vi.restoreAllMocks();
  Reflect.deleteProperty(document, 'hidden');
  localStorage.clear();
  sessionStorage.clear();
  window.history.replaceState(null, '', '/');
  document.querySelectorAll('html > div').forEach((el) => el.remove());
  document.body.inert = false;
  document.body.style.removeProperty('display');
  document.body.style.removeProperty('visibility');
});

it.each(contradictions)(
  '已选甲菜单仍在而候选矛盾 %#：保持受限，不重入、不清菜单、不挂载业务',
  async (reply) => {
    const { retry } = await restricted(reply);
    // 页签来回与计时器核对都不轮询、不重入；刷新只由用户触发一次。
    await visible(true);
    await visible(false);
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect(api.list).toHaveBeenCalledOnce();
    expect(window.location.reload).not.toHaveBeenCalled();
    retry.click();
    expect(window.location.reload).toHaveBeenCalledOnce();
  },
);

it('运行中重查得到矛盾候选时撤下业务并保持受限，不清菜单、不重入', async () => {
  api.list.mockResolvedValue(active);
  const { open } = await enter('1');
  const view = open();
  await settle();
  expect(api.scopes).toHaveBeenCalledOnce();
  expect(api.access).toHaveBeenCalledOnce();
  api.list.mockResolvedValue(missing);
  view
    .findComponent({ name: 'HcmPersonalScopes' })
    .vm.$emit('expiry', { bookId: '1', generation: 1 });
  await settle();
  expect(api.list).toHaveBeenCalledTimes(2);
  expect(api.scopes).toHaveBeenCalledOnce();
  expect(api.access).toHaveBeenCalledOnce();
  expect(api.codes).not.toHaveBeenCalled();
  expect(window.location.reload).not.toHaveBeenCalled();
  controls();
});

it('受限时退出只针对本次登录：服务端退出并清除本地访问后重载一次', async () => {
  const { exit } = await restricted(missing);
  exit.click();
  exit.click();
  await settle();
  expect(api.exit).toHaveBeenCalledOnce();
  expect(api.reset).toHaveBeenCalledOnce();
  expect(api.persist).toHaveBeenCalledOnce();
  expect(window.location.reload).toHaveBeenCalledOnce();
});

it('受限期间另一窗口完成有效选择时按新会话复核，不停留在旧遮蔽', async () => {
  const { bookEpoch } = await restricted(missing);
  const { BookEpoch } = await import('#/stores/book-epoch');
  const peer = new BookEpoch(bookEpoch.key);
  peer.sync();
  peer.begin();
  peer.finish('2');
  window.dispatchEvent(new Event('storage'));
  expect(window.location.reload).toHaveBeenCalledOnce();
  expect(window.location.pathname).toBe('/app/workbench');
});

it('主动刷新后服务与已选甲一致则按真实选择恢复工作台，不重选', async () => {
  const { retry } = await restricted(missing);
  api.list.mockResolvedValue(active);
  retry.click();
  expect(window.location.reload).toHaveBeenCalledOnce();
  renew();
  const { open } = await enter('1');
  open();
  await settle();
  expect(api.scopes).toHaveBeenCalledOnce();
  expect(api.access).toHaveBeenCalledOnce();
  expect(api.select).not.toHaveBeenCalled();
  expect(document.querySelector('html > div')).toBeNull();
  expect(document.body.inert).toBe(false);
});

// 正常撤回路径保持既有清场：整页转到选账页，由该页承接重选说明。
it('刷新后服务明确撤回甲：转选账页要求明确重选，不自动选乙', async () => {
  api.list.mockResolvedValue({ items: [b], mustReselect: true });
  const { open } = await enter('1');
  open();
  await settle();
  expect(window.location.reload).toHaveBeenCalledOnce();
  expect(window.location.pathname).toBe('/app/books');
  expect(api.codes).toHaveBeenCalledWith([]);
  expect(api.select).not.toHaveBeenCalled();
  expect(document.querySelector('html > div')).toBeNull();
});

it('首次登录且无重选要求时唯一候选仍直达，不受矛盾保护影响', async () => {
  api.list.mockResolvedValue({ items: [b] });
  const { open } = await enter();
  open();
  await settle();
  expect(api.select).toHaveBeenCalledOnce();
  expect(api.select).toHaveBeenCalledWith('2');
  expect(window.location.reload).not.toHaveBeenCalled();
});

// 模拟同源另一窗口在退出请求期间换登录或完成选账。
function peerSession(key: string, change: '新登录' | '新选账') {
  return async () => {
    const { BookEpoch } = await import('#/stores/book-epoch');
    const peer = new BookEpoch(key);
    peer.sync();
    if (change === '新登录') peer.login();
    else {
      peer.begin();
      peer.finish('2');
    }
  };
}

// 退出请求遇 401：认证仓库续期成功并轮换凭据代次；重试成功或断网都仍是同一登录同一选择。
it.each(['重试成功', '重试断网'])(
  '退出遇 401 续期后%s：仍清除本地访问与登录代次再重载',
  async (retry) => {
    const { bookEpoch, exit } = await restricted(missing);
    api.exit.mockImplementationOnce(async () => {
      bookEpoch.rotate();
      if (retry === '重试断网') throw new TypeError('Failed to fetch');
    });
    exit.click();
    exit.click();
    await settle();
    expect(api.exit).toHaveBeenCalledOnce();
    expect(api.reset).toHaveBeenCalledOnce();
    expect(api.persist).toHaveBeenCalledOnce();
    expect(bookEpoch.available()).toBe(false);
    expect(window.location.reload).toHaveBeenCalledOnce();
  },
);

it.each(['新登录', '新选账'] as const)(
  '退出请求期间另一窗口完成%s：旧退出不清除其会话',
  async (change) => {
    const { bookEpoch, exit } = await restricted(missing);
    api.exit.mockImplementationOnce(peerSession(bookEpoch.key, change));
    exit.click();
    await settle();
    expect(api.exit).toHaveBeenCalledOnce();
    expect(api.reset).not.toHaveBeenCalled();
    expect(bookEpoch.available()).toBe(true);
    expect(window.location.reload).toHaveBeenCalledOnce();
  },
);

// 真实浏览器会通知其他窗口，通知可能先于退出请求回来，也可能在之后、新页面回来之前才到。
// 两种先后都只为新会话重载一次。
it.each([
  ['新登录', '先到'],
  ['新登录', '后到'],
  ['新选账', '先到'],
  ['新选账', '后到'],
] as const)(
  '退出请求期间另一窗口完成%s，通知%s：只重载一次，不清除其会话',
  async (change, order) => {
    const { bookEpoch, exit } = await restricted(missing);
    const finish = peerSession(bookEpoch.key, change);
    const notify = () => window.dispatchEvent(new Event('storage'));
    api.exit.mockImplementationOnce(async () => {
      await finish();
      if (order === '先到') notify();
    });
    exit.click();
    await settle();
    if (order === '后到') notify();
    expect(api.exit).toHaveBeenCalledOnce();
    expect(window.location.reload).toHaveBeenCalledOnce();
    expect(api.reset).not.toHaveBeenCalled();
    expect(bookEpoch.available()).toBe(true);
  },
);

// 重载要等新页面回来才生效，这段时间旧页面的计时器还在跑，不能把已退出的人的业务内容重新露出来。
it('换账套被拒且核实不了时退出，重载完成前一直遮住原业务', async () => {
  api.list.mockResolvedValue(active);
  const { bookEpoch, open } = await enter('1');
  open();
  await settle();
  const { switchBook } = await import('#/stores/switch-book');
  api.select.mockRejectedValueOnce({ code: 403 });
  api.list.mockResolvedValue(missing);
  await expect(switchBook('2')).rejects.toMatchObject({ name: 'AbortError' });
  const { exit } = controls();
  exit.click();
  await settle();
  expect(bookEpoch.available()).toBe(false);
  expect(api.reset).toHaveBeenCalledOnce();
  window.dispatchEvent(new Event('storage'));
  expect(document.body.inert).toBe(true);
  expect(document.body.style.display).toBe('none');
  expect(window.location.reload).toHaveBeenCalledOnce();
});

// 注销成功后到重载前，能力清空不能让隐藏的业务树重新挂载（挂载即读取本人范围）。
it('受限退出成功后至重载前不重新挂载业务区', async () => {
  const { exit } = await restricted(missing);
  exit.click();
  await settle();
  expect(api.reset).toHaveBeenCalledOnce();
  expect(api.scopes).not.toHaveBeenCalled();
  expect(api.access).not.toHaveBeenCalled();
  expect(api.flow).not.toHaveBeenCalled();
  expect(api.list).toHaveBeenCalledOnce();
  expect(window.location.reload).toHaveBeenCalledOnce();
});

// 真实撤回：清码转选账到文档切换之间，工作台就绪条件不得放行业务区重挂载。
it('真实撤回清码转选账至重载前不重新挂载业务区', async () => {
  api.list.mockResolvedValue(active);
  const { open } = await enter('1');
  const view = open();
  await settle();
  expect(api.scopes).toHaveBeenCalledOnce();
  api.list.mockResolvedValue({ items: [b], mustReselect: true });
  view
    .findComponent({ name: 'HcmPersonalScopes' })
    .vm.$emit('expiry', { bookId: '1', generation: 1 });
  await settle();
  expect(api.codes).toHaveBeenCalledWith([]);
  expect(api.scopes).toHaveBeenCalledOnce();
  expect(api.access).toHaveBeenCalledOnce();
  expect(api.flow).toHaveBeenCalledOnce();
  expect(api.select).not.toHaveBeenCalled();
  expect(window.location.reload).toHaveBeenCalledOnce();
  expect(window.location.pathname).toBe('/app/books');
});
