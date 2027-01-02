import { reactive } from 'vue';

// 账套页：标题写现状，切换前说明影响，切换中、没有账套、读取失败各有各的说法。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Books from '../index.vue';

const mock = vi.hoisted(() => ({
  confirm: vi.fn(),
  logout: vi.fn(),
  session: {} as Record<string, any>,
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, data?: Record<string, unknown>) =>
    data ? `${key} ${Object.values(data).join('|')}` : key,
  useI18n: () => ({ t: (key: string) => key, locale: 'zh-CN' }),
}));
vi.mock('ant-design-vue', async (source) => ({
  ...(await source<object>()),
  Modal: { confirm: mock.confirm },
}));
vi.mock('#/stores', () => ({ useAuthStore: () => ({ logout: mock.logout }) }));
vi.mock('../../../../stores/book-monitor', () => ({
  bindPendingPage: vi.fn(),
}));
vi.mock('../../workbench/state', () => ({ hasChanged: () => false }));
vi.mock('../use-books', () => ({
  useBooks: () => ({ enabled: true, session: mock.session }),
}));

const a = { id: '1', name: '甲账套' };
const b = { id: '2', name: '乙账套' };
// 每个用例从已选甲账套开始，再改成需要的状态。
function open(change: Record<string, unknown> = {}) {
  Object.assign(mock.session, change);
  return mount(Books, {
    global: {
      stubs: { Booking: true, RouterLink: { template: '<a><slot /></a>' } },
    },
  });
}
beforeEach(() => {
  vi.resetAllMocks();
  mock.session = reactive({
    busy: false,
    created: undefined,
    issue: '',
    items: [a, b],
    load: vi.fn(),
    openings: [],
    refreshPending: vi.fn(),
    review: undefined,
    select: vi.fn(),
    state: { bookId: '1', mode: 'ready' },
  });
});

it('标题写现在用的是哪个账套，当前那一行给出图形和文字', () => {
  const view = open();
  expect(view.findAll('h1')).toHaveLength(1);
  expect(view.get('h1').text()).toBe('osAccess.books.now 甲账套');
  expect(view.findAll('li [data-testid="book-current"]')).toHaveLength(1);
  expect(view.find('[data-testid="book-current"] svg').exists()).toBe(true);
  expect(view.get('[data-testid="book-2"]').attributes('aria-label')).toBe(
    'osAccess.books.switchTo 乙账套',
  );
});

it('有别的账套可选才说明切换会怎样，只有一个就直说', () => {
  expect(open().text()).toContain('osAccess.books.effectTitle');
  const single = open({ items: [a] });
  expect(single.text()).not.toContain('osAccess.books.effectTitle');
  expect(single.text()).toContain('osAccess.books.only');
});

it('确认后写明正在切换到哪个账套，期间不能再点', async () => {
  const view = open();
  await view.get('[data-testid="book-2"]').trigger('click');
  expect(mock.session.select).not.toHaveBeenCalled();
  mock.session.select = vi.fn(() => {
    mock.session.busy = true;
    return new Promise(() => {});
  });
  void mock.confirm.mock.calls[0]?.[0].onOk();
  await flushPromises();
  expect(mock.session.select).toHaveBeenCalledWith('2');
  const moving = view.get('[data-testid="book-moving"]');
  expect(moving.attributes('role')).toBe('status');
  expect(moving.text()).toContain('osAccess.books.moving 乙账套');
  expect(
    view.get('[data-testid="book-2"]').attributes('disabled'),
  ).toBeDefined();
});

it('没有账套时说明找谁、开通后怎么做，不显示清单', () => {
  const view = open({ items: [], state: { bookId: '', mode: 'limited' } });
  expect(view.get('h1').text()).toBe('osAccess.books.none');
  const limited = view.get('[data-testid="book-limited"]');
  expect(limited.text()).toContain('limited');
  expect(limited.text()).toContain('osAccess.books.limitedNext');
  expect(view.find('ul').exists()).toBe(false);
});

it('正在读取不说没有账套，读取失败立即读出', () => {
  const state = { bookId: '', mode: 'limited' };
  const loading = open({ busy: true, items: [], state });
  expect(loading.find('[aria-busy="true"]').exists()).toBe(true);
  expect(loading.find('[data-testid="book-limited"]').exists()).toBe(false);
  expect(loading.get('h1').text()).toBe('title');
  const failed = open({ busy: false, issue: 'loadFailure' });
  expect(failed.get('[data-testid="book-error"]').attributes('role')).toBe(
    'alert',
  );
  expect(failed.get('h1').text()).toBe('title');
  expect(failed.find('[data-testid="book-limited"]').exists()).toBe(false);
});

it('还没选账套时标题写有几个可以进', () => {
  const view = open({ state: { bookId: '', mode: 'select' } });
  expect(view.get('h1').text()).toBe('osAccess.books.pick 2');
  expect(view.find('[data-testid="book-pending"]').exists()).toBe(true);
  expect(view.get('[data-testid="book-1"]').attributes('aria-label')).toBe(
    'osAccess.books.enter 甲账套',
  );
});
