// 入职和异动清单页的两条外框要求：换页时不留空白，操作多的行不被截断。
import { createApp, nextTick, reactive } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import EntryPage from '#/views/app/personnel-entry/index.vue';
import MovePage from '#/views/app/personnel-move/index.vue';

const port = vi.hoisted(() => ({ grid: vi.fn() }));
vi.mock('vue-router', () => ({
  useRoute: () => ({ name: '', query: {} }),
  useRouter: () => ({ replace: vi.fn() }),
}));
vi.mock('ant-design-vue', () => ({ notification: { info: vi.fn() } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('#/api', () => ({
  personnelApi: { PersonnelCapabilities: async () => ({ items: [] }) },
  personnelFailure: () => 0,
  personnelLabel: (_: string, value: string) => value,
  personnelMessage: () => '',
  personnelPaging: (page: object) => page,
  usePersonnel: () => ({}),
}));
// 只记下页面最终交给表格的配置。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: (config: object) => {
    port.grid(config);
    return [
      { template: '<div>清单</div>' },
      { grid: { remove: vi.fn() }, reload: vi.fn(), setGridOptions: vi.fn() },
    ];
  },
}));
// 表格配置用真实的公共写法，其余外壳只留插槽。
vi.mock('#/views/app/personnel/shared', async () => ({
  ...(await vi.importActual<object>('../personnel-grid')),
  PersonnelList: { template: '<div><slot /></div>' },
  PersonnelState: { template: '<i />' },
  PersonnelTag: { template: '<i />' },
}));
vi.mock('#/views/app/workflow/tickets', async () => ({
  ...(await vi.importActual<object>('#/views/app/workflow/tickets/progress')),
  ...(await vi.importActual<object>(
    '#/views/app/workflow/tickets/route-owner',
  )),
  ...(await vi.importActual<object>('#/views/app/workflow/tickets/rows')),
  ...(await vi.importActual<object>('#/views/app/workflow/tickets/text')),
  RowActions: { template: '<i />' },
  TicketFrame: { template: '<main><slot /></main>' },
  TicketQuery: { template: '<i />' },
  TicketState: { template: '<i />' },
}));
// 办理抽屉各有自己的测试。
const blank = vi.hoisted(() => () => ({ default: { template: '<i />' } }));
vi.mock('#/views/app/personnel-entry/entry-action.vue', blank);
vi.mock('#/views/app/personnel-entry/entry-detail.vue', blank);
vi.mock('#/views/app/personnel-entry/entry-filters.vue', blank);
vi.mock('#/views/app/personnel-entry/issue-drawer.vue', blank);
vi.mock('#/views/app/personnel-entry/proxy/index.vue', blank);
vi.mock('#/views/app/personnel-entry/rehire/index.vue', blank);
vi.mock('#/views/app/personnel-move/action.vue', blank);
vi.mock('#/views/app/personnel-move/editor.vue', blank);

// 按外壳的过渡和缓存方式切页。
function shell(page: object) {
  const current = reactive({ page: 'Page' });
  const host = document.createElement('div');
  const app = createApp({
    components: { Next: { template: '<div>下一页正文</div>' }, Page: page },
    setup: () => ({ current }),
    template:
      '<Transition appear mode="out-in" name="fade-slide"><KeepAlive><component :is="current.page" :key="current.page" /></KeepAlive></Transition>',
  });
  app.component('AButton', { template: '<button><slot /></button>' });
  app.mount(host);
  return { app, current, host };
}
beforeEach(() => vi.clearAllMocks());

const pages = [
  ['入职', EntryPage],
  ['异动', MovePage],
] as const;

// 只数元素看不出与根并列的注释，必须走完一次离场。
it.each(pages)('离开%s页后下一页能显示', async (_, page) => {
  const { app, current, host } = shell(page);
  await nextTick();
  expect(host.textContent).toContain('清单');
  current.page = 'Next';
  await vi.waitFor(() => expect(host.textContent).toContain('下一页正文'));
  app.unmount();
});

// 表格全局按单行显示，会盖过列配置，截掉排在后面的取消办理和查看。
it.each(pages)('%s页一行有多个操作时允许表格按内容撑高', (_, page) => {
  const { app } = shell(page);
  expect(port.grid.mock.calls[0]?.[0].gridOptions.showOverflow).toBe(false);
  app.unmount();
});
