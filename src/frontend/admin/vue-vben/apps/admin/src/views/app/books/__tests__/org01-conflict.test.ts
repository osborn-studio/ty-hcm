// PRD 90、187、236、269。复核矛盾时应用尚未挂载，只能通过遮蔽层核验或退出。
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { BookSession } from '../book-session';

const api = vi.hoisted(() => ({
  list: vi.fn(),
  logout: vi.fn(),
  open: vi.fn(),
  persist: vi.fn(),
  reset: vi.fn(),
  select: vi.fn(),
}));
vi.mock('#/api/composables/books', () => ({
  listBooks: api.list,
  selectBook: api.select,
}));
vi.mock('#/router', () => ({
  router: { resolve: (href: string) => ({ href }) },
}));
vi.mock('#/transport/rest', () => ({ releaseBookRequests: vi.fn() }));
vi.mock('#/plugins/vue-query', () => ({ queryClient: {} }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    $persist: api.persist,
    $reset: api.reset,
    accessToken: true,
  }),
}));

const b = { id: '2', name: '乙' };
const cases = [
  { items: [b] },
  { items: [b], mustReselect: false },
  { items: [b], mustReselect: true, selectedId: '2' },
];
beforeEach(() => {
  vi.resetModules();
  vi.resetAllMocks();
  vi.spyOn(window.location, 'reload').mockImplementation(() => {});
  Object.defineProperty(navigator, 'locks', {
    configurable: true,
    value: { request: (_: string, run: () => unknown) => run() },
  });
  api.select.mockRejectedValue({ code: 403 });
});
afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
  document.querySelectorAll('html > div').forEach((el) => el.remove());
  document.body.inert = false;
  document.body.style.removeProperty('display');
  document.body.style.removeProperty('visibility');
});

// 直接子节点在 inert 的业务正文外，不能把另一个隐藏按钮计作退出。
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

// 首次拒选后重新加载模块，保留共享存储，模拟下一文档启动时接管。
async function denied(reply: (typeof cases)[number]) {
  const { bookEpoch } = await import('../../../../stores/book-epoch');
  const { switchBook } = await import('../../../../stores/switch-book');
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('1');
  api.list.mockResolvedValue(reply);
  await expect(switchBook('2')).rejects.toMatchObject({ name: 'AbortError' });
  expect(bookEpoch.current()).toBe(false);
  expect(bookEpoch.capture()?.book).toBe('1');
  const { panel, retry } = controls();
  retry.click();
  expect(window.location.reload).toHaveBeenCalledTimes(1);
  panel?.remove();
  vi.resetModules();
  const { watchBook } = await import('../../../../stores/book-monitor');
  expect(await watchBook(api.logout)).toBe(false);
  expect(api.list).toHaveBeenCalledTimes(2);
  expect(api.select).toHaveBeenCalledTimes(1);
  const { exit } = controls();
  return { exit, ...(await import('../../../../stores/book-epoch')) };
}

it.each(cases)(
  '拒选复核异常 %# 刷新后可退出，新登录无旧标记',
  async (reply) => {
    const { bookEpoch, exit } = await denied(reply);
    const old = bookEpoch.capture();
    const history = bookEpoch.history().key;
    exit.click();
    exit.click();
    await vi.waitFor(() => expect(api.persist).toHaveBeenCalledTimes(1));
    expect(api.logout).toHaveBeenCalledTimes(1);
    expect(api.reset).toHaveBeenCalledTimes(1);
    expect(bookEpoch.available()).toBe(false);
    expect(localStorage.getItem(history)).toBeNull();
    bookEpoch.login();
    expect(bookEpoch.capture()?.login).not.toBe(old?.login);
    expect(bookEpoch.capture()?.pending).toBe(false);
    expect(bookEpoch.conflict()).toBeUndefined();
    expect(bookEpoch.history().decide(['2'], '', false, false)).toBe('auto');
  },
);

it.each(cases)('拒选复核异常 %# 恢复后只允许手选', async (reply) => {
  const { BookEpoch, bookEpoch } = await denied(reply);
  api.list.mockResolvedValue({ items: [b], mustReselect: true });
  const { watchBook } = await import('../../../../stores/book-monitor');
  expect(await watchBook(api.logout)).toBe(false);
  expect(document.body.inert).toBe(true);
  const fresh = new BookEpoch(bookEpoch.key);
  expect(fresh.capture()?.pending).toBe(false);
  expect(fresh.capture()?.conflict).toBeUndefined();
  const session = new BookSession(api, () => true, fresh.history());
  await session.load();
  expect(session.state.mode).toBe('select');
  expect(api.select).toHaveBeenCalledTimes(1);
  api.select.mockResolvedValue({});
  await session.select('2');
  expect(api.select).toHaveBeenCalledTimes(2);
  expect(api.logout).not.toHaveBeenCalled();
});

it.each(['点击前', '请求中'])(
  '退出%s其他窗口重新登录，保留新会话',
  async (when) => {
    const { BookEpoch, bookEpoch, exit } = await denied({ items: [b] });
    const peer = new BookEpoch(bookEpoch.key);
    if (when === '点击前') peer.login();
    else api.logout.mockImplementationOnce(async () => peer.login());
    exit.click();
    await vi.waitFor(() =>
      expect(window.location.reload).toHaveBeenCalledTimes(2),
    );
    expect(api.logout).toHaveBeenCalledTimes(when === '点击前' ? 0 : 1);
    expect(api.reset).not.toHaveBeenCalled();
    expect(api.persist).not.toHaveBeenCalled();
    expect(peer.current()).toBe(true);
    expect(peer.history().decide(['2'], '', false, false)).toBe('auto');
  },
);
