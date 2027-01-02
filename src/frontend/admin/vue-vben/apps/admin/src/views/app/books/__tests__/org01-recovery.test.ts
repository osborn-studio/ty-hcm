// 保留真实页面生命周期、选账事务与代次，只替换传输、导航和弹窗。
import { createApp, nextTick } from 'vue';

import {
  afterAll,
  afterEach,
  beforeAll,
  beforeEach,
  expect,
  it,
  vi,
} from 'vitest';

import { BookEpoch, bookEpoch } from '../../../../stores/book-epoch';
import { watchBook } from '../../../../stores/book-monitor';
import { BookSession } from '../book-session';
import Books from '../index.vue';

const api = vi.hoisted(() => ({
  list: vi.fn(),
  select: vi.fn(),
  confirm: vi.fn(),
  logout: vi.fn(),
  open: vi.fn(),
}));
vi.mock('#/api/composables/books', () => ({
  listBooks: api.list,
  selectBook: api.select,
  openBook: api.open,
}));
vi.mock('#/router', () => ({
  router: { resolve: (href: string) => ({ href }) },
}));
vi.mock('#/transport/rest', () => ({ releaseBookRequests: vi.fn() }));
vi.mock('#/plugins/vue-query', () => ({ queryClient: {} }));
vi.mock('#/stores', () => ({ useAuthStore: () => ({ logout: api.logout }) }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessToken: true,
    accessCodes: ['hcm:books:enabled', 'hcm:books:required'],
  }),
  useTabbarStore: () => ({ $reset: vi.fn(), $persist: vi.fn() }),
}));
vi.mock('@vben/common-ui', () => ({ Page: 'div' }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key, locale: 'zh-CN' }),
}));
vi.mock('ant-design-vue', () => ({
  Alert: 'aside',
  Button: 'button',
  Modal: { confirm: api.confirm },
  Tag: 'span',
}));
vi.mock('../booking.vue', () => ({ default: 'div' }));

const a = { id: '1', name: '甲' };
const b = { id: '2', name: '乙' };
const both = { items: [a, b] };
const active = { ...both, selectedId: '1' };
const reselect = { items: [b], mustReselect: true };
const reload = vi.spyOn(window.location, 'reload').mockImplementation(() => {});
const root = document.createElement('div');
let app: ReturnType<typeof createApp>;
let timers: number[] = []; // 监控的定时检查，测试结束时要停

// 同一文档只注册一次监控，模拟锁仅串行执行当前事务。
beforeAll(async () => {
  document.body.append(root);
  Object.defineProperty(navigator, 'locks', {
    configurable: true,
    value: { request: (_: string, run: () => unknown) => run() },
  });
  bookEpoch.login();
  const interval = vi.spyOn(window, 'setInterval');
  await watchBook(api.logout);
  timers = interval.mock.results.map(({ value }) => value);
  interval.mockRestore();
});
beforeEach(() => {
  vi.clearAllMocks();
  bookEpoch.login();
  api.list.mockResolvedValue(both);
  api.select.mockRejectedValue({ code: 403 });
  app = createApp(Books);
  app.component('RouterLink', { template: '<a><slot /></a>' });
});
afterEach(() => app.unmount());
// 不停掉的话，页面环境拆掉后它还会去读页面，偶尔让整轮测试报错。
afterAll(() => {
  expect(timers).toHaveLength(1);
  for (const timer of timers) window.clearInterval(timer);
});

function get(id: string) {
  return root.querySelector<HTMLButtonElement>(`[data-testid="${id}"]`);
}
function click(id: string) {
  const button = get(id);
  if (!button) throw new Error('缺少选账操作');
  button.click();
}
async function confirmSwitch() {
  const dialog = api.confirm.mock.calls[0]?.[0];
  if (!dialog) throw new Error('缺少切换确认');
  await dialog.onOk();
}
async function mount() {
  app.mount(root);
  await settle();
}
async function settle() {
  await new Promise((resolve) => setTimeout(resolve, 0));
  await nextTick();
}
async function restore() {
  for (const hidden of [true, false]) {
    Object.defineProperty(document, 'hidden', {
      configurable: true,
      value: hidden,
    });
    document.dispatchEvent(new Event('visibilitychange'));
  }
  await settle();
}

// A、B 两个起点均要保留草稿、复核原权并再次确认。
it.each(['首登服务直选', '手选'])(
  '%s 甲账恢复和拒选后仍保留甲，重试先确认',
  async (kind) => {
    if (kind === '手选') {
      bookEpoch.begin();
      bookEpoch.finish('1');
    }
    api.list
      .mockResolvedValueOnce({ items: [a], selectedId: '1' })
      .mockResolvedValue(active);
    await mount();
    const draft = document.createElement('input');
    draft.value = '草稿';
    document.body.append(draft);
    await restore();
    expect(bookEpoch.capture()?.book).toBe('1');
    expect(new BookEpoch(bookEpoch.key).capture()?.book).toBe('1');
    expect(reload).not.toHaveBeenCalled();
    click('book-refresh');
    await settle();
    click('book-2');
    click('book-2');
    expect(api.confirm).toHaveBeenCalledTimes(1);
    expect(api.select).not.toHaveBeenCalled();
    await confirmSwitch();
    await settle();
    expect(bookEpoch.capture()?.pending).toBe(false);
    expect(document.body.inert).toBe(false);
    expect(get('book-current')).toBeTruthy();
    expect(draft.isConnected && draft.value).toBe('草稿');
    expect(reload).not.toHaveBeenCalled();
    click('book-2');
    expect(api.confirm).toHaveBeenCalledTimes(2);
    expect(api.select).toHaveBeenCalledTimes(1);
    draft.remove();
  },
);

// C 只发可见性事件，刷新和其他窗口的选择历史来自同一登录。
it.each(['empty', 'failure'])(
  '仅可见性恢复 %s 后空页可退出，跨页只余乙不提交',
  async (kind) => {
    await mount();
    if (kind === 'empty') api.list.mockResolvedValueOnce({ items: [] });
    else api.list.mockRejectedValueOnce(new Error('offline'));
    await restore();
    expect(get('book-2')).toBeNull();
    expect(get(kind === 'empty' ? 'book-limited' : 'book-error')).toBeTruthy();
    expect(get('book-logout')?.disabled).toBe(false);
    expect(document.body.inert).toBe(false);
    api.list.mockResolvedValue({ items: [b] });
    click('book-refresh');
    await settle();
    const peer = new BookSession(
      api,
      () => true,
      new BookEpoch(bookEpoch.key).history(),
    );
    await peer.load();
    expect(peer.state.mode).toBe('select');
    expect(get('book-pending')).toBeTruthy();
    expect(api.select).not.toHaveBeenCalled();
  },
);

// D 新一轮聚焦淘汰旧候选。写入期间的聚焦和重复点击不发起请求。
it('聚焦替代未决读取，迟到单候选无效，写入防重', async () => {
  await mount();
  let finish!: (value: unknown) => void;
  api.list.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  click('book-refresh');
  api.list.mockResolvedValueOnce({ items: [] });
  window.dispatchEvent(new Event('focus'));
  await settle();
  expect(api.list).toHaveBeenCalledTimes(3);
  finish({ items: [b] });
  await settle();
  expect(get('book-limited')).toBeTruthy();
  expect(api.select).not.toHaveBeenCalled();
  click('book-refresh');
  await settle();
  api.select.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  click('book-2');
  window.dispatchEvent(new Event('focus'));
  click('book-2');
  await settle();
  expect(api.select).toHaveBeenCalledTimes(1);
  expect(api.list).toHaveBeenCalledTimes(4);
  finish({});
  await settle();
});

// E 刷新接管中断事务，重选标志缺失时仍须受限。
it('重载接管后原账撤权，受限待选事实跨刷新，未经确认不能进入乙', async () => {
  const first = new BookEpoch('interrupted-selection');
  first.login();
  first.begin();
  first.finish('1');
  first.begin();
  const takeover = new BookEpoch(first.key);
  await takeover.recover(async () => takeover.retire());
  const fresh = new BookEpoch(first.key);
  expect(fresh.capture()?.pending).toBe(false);
  const view = new BookSession(api, () => true, fresh.history());
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  api.list.mockResolvedValueOnce({ items: [b] }).mockResolvedValue(reselect);
  await view.load();
  expect(view.issue).toBe('conflict');
  expect(log.mock.calls).toEqual([
    ['[选账] 契约异常', '原选择失效但缺少重选标志'],
  ]);
  log.mockRestore();
  await view.load();
  expect(view.state.mode).toBe('select');
  expect(api.select).not.toHaveBeenCalled();
  fresh.logout();
  await mount();
});

// E 旧文档保持遮蔽，新文档收到重选要求，允许手选或退出。
it('原账撤权且拒选后转入受限选账，新代次不再卡在事务中', async () => {
  api.list.mockResolvedValueOnce(active).mockResolvedValue(reselect);
  await mount();
  const peer = new BookEpoch(bookEpoch.key);
  click('book-2');
  await confirmSwitch();
  expect(peer.changed()).toBe('selection');
  expect(bookEpoch.current()).toBe(false);
  expect(document.body.inert).toBe(true);
  expect(window.location.pathname).toBe('/app/books');
  expect(reload).toHaveBeenCalledTimes(1);
  const fresh = new BookEpoch(peer.key);
  expect(fresh.capture()?.pending).toBe(false);
  const page = new BookSession(api, () => true, fresh.history());
  await page.load();
  expect(page.state.mode).toBe('select');
  expect(api.select).toHaveBeenCalledTimes(1);
  await page.select('2');
  expect(api.select).toHaveBeenCalledTimes(2);
  fresh.logout();
  expect(fresh.available()).toBe(false);
});
