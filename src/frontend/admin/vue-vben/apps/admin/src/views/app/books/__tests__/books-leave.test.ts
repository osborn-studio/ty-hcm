// 离开账套页的换页过渡。测试库的 mount 会把过渡换成替身，所以单独放一个文件，只用真实的应用。
import { createApp, nextTick, reactive } from 'vue';

import { expect, it, vi } from 'vitest';

import Books from '../index.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key, locale: 'zh-CN' }),
}));
vi.mock('#/stores', () => ({ useAuthStore: () => ({}) }));
vi.mock('../../../../stores/book-monitor', () => ({
  bindPendingPage: vi.fn(),
}));
vi.mock('../../workbench/state', () => ({ hasChanged: () => false }));
vi.mock('../use-books', () => ({
  useBooks: () => ({
    enabled: true,
    session: {
      items: [{ id: '1', name: '甲账套' }],
      load: vi.fn(),
      openings: [],
      refreshPending: vi.fn(),
      state: { bookId: '1', mode: 'ready' },
    },
  }),
}));

// 说明与根元素并列时，过渡收不了尾，选完账套的下一页会一直空白。
it('离开账套页后下一页能显示', async () => {
  const current = reactive({ page: 'Books' });
  const host = document.createElement('div');
  const app = createApp({
    components: { Books, Next: { template: '<div>下一页正文</div>' } },
    setup: () => ({ current }),
    template:
      '<Transition appear mode="out-in" name="fade-slide"><KeepAlive><component :is="current.page" :key="current.page" /></KeepAlive></Transition>',
  });
  app.component('RouterLink', { template: '<a><slot /></a>' });
  app.mount(host);
  await nextTick();
  expect(host.textContent).toContain('甲账套');
  current.page = 'Next';
  await vi.waitFor(() => expect(host.textContent).toContain('下一页正文'));
  app.unmount();
});
