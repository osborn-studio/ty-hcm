// 挂载员工清单，替换表格外壳和网络，只验人数、分段、手机清单和顶栏带来的姓名。
import { nextTick, reactive, ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { ask } from '#/layouts/shell/asked';

import RosterTable from '../roster-table.vue';

const service = vi.hoisted(() => ({
  ListDaily: vi.fn(), // 名单
  PersonnelCapabilities: vi.fn(), // 可办动作
}));
const grid = vi.hoisted(() => ({ load: undefined as unknown })); // 表格取数
const phone = vi.hoisted(() => ({ value: undefined as unknown })); // 屏幕宽度
const route = reactive({
  name: 'PersonnelRoster',
  query: {} as Record<string, string | undefined>,
});
const router = { push: vi.fn(), replace: vi.fn() };

vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => router,
}));
vi.mock('@vueuse/core', () => ({
  useMediaQuery: () => phone.value,
  useWindowSize: () => ({ height: ref(900) }),
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-labels')),
  onPersonnelClear: vi.fn(),
  // 可办动作单独取，被拒时不影响名册。
  personnelApi: { PersonnelCapabilities: service.PersonnelCapabilities },
  personnelFailure: (error: { code?: number }) => error.code,
  personnelPaging: (paging: { page: number; pageSize: number }) => ({
    page: paging.page,
    size: paging.pageSize,
  }),
  usePersonnel: () => ({ roster: service }),
}));

// 表格外壳只保留取数、页码和插槽，行由最近一次取数结果给出。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: (setup: { gridOptions: { proxyConfig: never } }) => {
    const rows = ref<object[]>([]);
    const pager = { currentPage: 1, pageSize: 20 };
    const { query: read } = (
      setup.gridOptions.proxyConfig as {
        ajax: { query: (at: object) => Promise<{ items: object[] }> };
      }
    ).ajax;
    const query = async () => {
      const result = await read({ page: pager });
      rows.value = result.items;
    };
    const reload = () => {
      pager.currentPage = 1;
      return query();
    };
    grid.load = reload;
    return [
      {
        setup: () => ({ rows }),
        template: `<div class="grid"><slot name="table-title"/>
          <div v-for="row in rows" :key="row.key" class="grid-row">
            <slot name="name" :row="row"/><slot name="status" :row="row"/>
          </div><slot v-if="!rows.length" name="empty"/></div>`,
      },
      {
        grid: { getProxyInfo: () => ({ pager }), reloadData: vi.fn() },
        query,
        reload,
        setGridOptions: vi.fn(),
      },
    ];
  },
}));
vi.mock('../shared', () => ({
  columnWidth: (width: number) => width,
  personnelGrid: (_: unknown, load: (query: object) => unknown) => ({
    proxyConfig: {
      ajax: {
        query: ({
          page,
        }: {
          page: { currentPage: number; pageSize: number };
        }) =>
          load({ paging: { page: page.currentPage, pageSize: page.pageSize } }),
      },
    },
  }),
}));
vi.mock('../detail-drawer.vue', () => ({
  default: { props: ['query'], template: '<aside>{{ query.key }}</aside>' },
}));
vi.mock('../export-drawer.vue', () => ({
  default: {
    methods: { clear() {}, open() {} },
    props: ['conditions'],
    template: '<i class="exporter">{{ conditions }}</i>',
  },
}));
vi.mock('../opening/index.vue', () => ({ default: { template: '<i/>' } }));

const row = {
  key: 'K1',
  fields: { name: '合成上级', staffNo: '0008', store: 'S1', status: 'REGULAR' },
  names: { store: '一店' },
  actions: ['DETAIL'],
  multiple: true,
};
const field = {
  props: ['value'],
  emits: ['update:value'],
  template:
    '<input :value="value" @input="$emit(\'update:value\', $event.target.value)" />',
};
const button = {
  props: ['htmlType'],
  template: '<button :type="htmlType || \'button\'"><slot/></button>',
};

// 每次挂载后由表格触发首次取数，与实际组件的次序一致。
async function open() {
  const view = mount(RosterTable, {
    attachTo: document.body,
    global: {
      mocks: { $t: (key: string) => key },
      stubs: {
        'a-button': button,
        'a-date-picker': field,
        'a-input': field,
        'a-select': field,
      },
    },
  });
  await (grid.load as () => Promise<void>)();
  await flushPromises();
  return view;
}
const input = (view: Awaited<ReturnType<typeof open>>, name: string) =>
  view.get<HTMLInputElement>(`[id$="${name}"]`);
const asked = () => service.ListDaily.mock.calls.at(-1)?.[0];

beforeEach(() => {
  route.query = {};
  route.name = 'PersonnelRoster';
  phone.value = ref(false);
  service.ListDaily.mockReset().mockResolvedValue({
    day: '2026-12-28',
    filters: {},
    items: [row],
    snapshot: 's1',
    total: 21,
  });
  service.PersonnelCapabilities.mockResolvedValue({
    items: [{ action: 'entry' }, { action: 'export' }],
  });
});
afterEach(() => {
  vi.useRealTimers();
  document.body.innerHTML = '';
});

it('标题写当前分段的人数，一页只有一个一级标题', async () => {
  const view = await open();
  expect(view.findAll('h1')).toHaveLength(1);
  expect(view.get('h1').text()).toBe(
    'personnelRoster.ACTIVE personnelRoster.people:21',
  );
  expect(asked()).toEqual({ page: 1, size: 20, tab: 'ACTIVE' });
  expect(input(view, 'day').element.value).toBe('2026-12-28');
  view.unmount();
});

// 只有查看权的店长没有任何办理能力，服务端拒绝能力查询时只收起按钮。
it('取不到办理能力时名册照常显示，没有办理按钮', async () => {
  const button = 'personnelRoster.entry';
  const normal = await open();
  expect(normal.text()).toContain(button);
  normal.unmount();
  service.PersonnelCapabilities.mockRejectedValueOnce({ code: 403 });
  const view = await open();
  expect(view.get('h1').text()).toContain('people:21');
  expect(view.text()).not.toContain(button);
  view.unmount();
});

it('没读到时标题不写 0 人，给出重新读取', async () => {
  service.ListDaily.mockRejectedValue({ code: 500 });
  const view = await open();
  expect(view.get('h1').text()).toBe('personnelRoster.title');
  expect(view.get('[role=alert]').text()).not.toContain('people');
  service.ListDaily.mockResolvedValue({ items: [], snapshot: 's2', total: 0 });
  await view.get('[role=alert] button').trigger('click');
  await flushPromises();
  expect(view.get('h1').text()).toContain('people:0');
  view.unmount();
});

// 只有查看权的人没有任何办理动作，后端单独给出可看的门店和截止时刻。
it('只能查看的人看得到名单，没有办理按钮，到点收起后可以重新读取', async () => {
  // 手机清单直接用页面自己的行，不经过表格替身。
  phone.value = ref(true);
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  service.PersonnelCapabilities.mockResolvedValue({
    items: [],
    rosterEntries: [
      {
        action: 'roster',
        objectId: 'a',
        until: new Date(Date.now() + 60_000).toISOString(),
      },
    ],
  });
  const view = await open();
  expect(view.get('.roster-card').text()).toContain('合成上级');
  expect(view.text()).not.toContain('personnelRoster.entry');
  expect(view.text()).not.toContain('personnelRoster.export');
  // 到点先清空姓名，不说成没有权限，重新读取时由后端再核一次。
  await vi.advanceTimersByTimeAsync(60_001);
  expect(view.get('h1').text()).toBe('personnelRoster.title');
  expect(view.text()).toContain('osRoster.changedHint');
  view.unmount();
});

it('切换分段从第一页重新查，当前分段读屏能听到', async () => {
  const view = await open();
  const tabs = view.findAll('[role=group] button');
  expect(tabs.map((tab) => tab.text())).toEqual([
    'personnelRoster.ACTIVE',
    'personnelRoster.PENDING',
    'personnelRoster.EXITED',
    'personnelRoster.ALL',
  ]);
  await tabs[2]?.trigger('click');
  await flushPromises();
  expect(asked()).toMatchObject({ page: 1, tab: 'EXITED' });
  expect(asked()).not.toHaveProperty('snapshot');
  expect(view.findAll('[aria-pressed=true]').map((tab) => tab.text())).toEqual([
    'personnelRoster.EXITED',
  ]);
  view.unmount();
});

it('姓名按钮只读出姓名，状态有图形，两家公司任职是文字', async () => {
  const view = await open();
  const name = view.get('.grid-row button');
  expect(name.text()).toBe('合成上级');
  expect(view.get('.os-status').text()).toBe('personnel.status_REGULAR');
  expect(view.get('.grid-row').text()).toContain('personnelRoster.multiple');
  await name.trigger('click');
  expect(view.get('aside').text()).toBe('K1');
  view.unmount();
});

// 手机不显示表格，用同一份名单列成清单，翻页沿用同一份查询依据。
it('手机上改成清单，翻页仍用同一份名单', async () => {
  phone.value = ref(true);
  const view = await open();
  expect(view.get('.grid').element).toHaveProperty('style.display', 'none');
  const items = view.findAll('ul > li');
  expect(items).toHaveLength(1);
  expect(items[0]?.text()).toContain('0008');
  expect(items[0]?.text()).toContain('一店');
  await view.get('[data-next]').trigger('click');
  await flushPromises();
  expect(asked()).toMatchObject({ page: 2, snapshot: 's1' });
  expect(view.get('[data-next]').attributes()).toHaveProperty('disabled');
  view.unmount();
});

// 顶栏查找只提供第一次的条件，之后以页面上的为准。文字在内存里传，不进网址。
it('顶栏带来文字时第一次就按它查，并填进输入框，只用一次', async () => {
  ask('/app/personnel', '合成上级');
  const view = await open();
  expect(service.ListDaily).toHaveBeenCalledOnce();
  expect(asked()).toMatchObject({ search: '合成上级', tab: 'ACTIVE' });
  expect(input(view, 'search').element.value).toBe('合成上级');
  view.unmount();
  const again = await open();
  expect(asked()).not.toHaveProperty('search');
  again.unmount();
});

it('停在清单页时又查了一次就重新查，旧条件不留', async () => {
  const view = await open();
  await input(view, 'store').setValue('S1');
  await view.get('form').trigger('submit');
  ask('/app/personnel', '0008');
  await nextTick();
  await flushPromises();
  expect(asked()).toMatchObject({ search: '0008' });
  expect(asked()).not.toHaveProperty('filters');
  expect(input(view, 'search').element.value).toBe('0008');
  view.unmount();
});

it('手动改过条件后以页面上的为准，查别的页面时不重新查', async () => {
  ask('/app/personnel', '合成上级');
  const view = await open();
  await input(view, 'search').setValue('');
  await view.get('form').trigger('submit');
  await flushPromises();
  expect(asked()).not.toHaveProperty('search');
  const count = service.ListDaily.mock.calls.length;
  ask('/app/workbench/pending', '别的页面');
  await nextTick();
  await flushPromises();
  expect(service.ListDaily).toHaveBeenCalledTimes(count);
  view.unmount();
});
