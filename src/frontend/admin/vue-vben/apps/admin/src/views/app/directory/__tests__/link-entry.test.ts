// 用户页怎么进入对应员工：工具栏入口、从用户详情转过去、没保存的修改先问。
import { ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import DirectoryPage from '../directory-page.vue';

// 抽屉替身照真实规则走：关闭前先问，同意后才通知已关闭。
const sheet = vi.hoisted(() => ({
  options: {} as {
    onBeforeClose?: () => boolean;
    onOpenChange?: (open: boolean) => void;
  },
}));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: (options: typeof sheet.options) => {
    sheet.options = options;
    return [
      { template: '<div data-testid="edit-drawer"><slot /></div>' },
      {
        close: () => {
          if (options.onBeforeClose?.() !== false)
            options.onOpenChange?.(false);
        },
        open: () => options.onOpenChange?.(true),
      },
    ];
  },
}));
const state = vi.hoisted(() => ({ value: {} as Record<string, unknown> }));
vi.mock('../data', () => ({
  directoryEmptyMessage: () => 'empty',
  status: () => 0,
  useDirectory: () => state.value,
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '', query: {} }) }));
vi.mock('#/stores/authentication.store', () => ({ useAuthStore: () => ({}) }));
vi.mock('#/api/composables/directory', () => ({ saveDirectory: vi.fn() }));
// 其余抽屉各有自己的测试。
const blank = vi.hoisted(() => () => ({ default: { template: '<i />' } }));
vi.mock('../../access/access-drawer.vue', blank);
vi.mock('../../access/holds-entry.vue', blank);
vi.mock('../../opm/org_unit/approval-drawer.vue', blank);
vi.mock('../../opm/org_unit/org-panel.vue', blank);
vi.mock('../../permission/role/role-members.vue', blank);
vi.mock('../../permission/role/role-workspace.vue', blank);
vi.mock('../directory-filters.vue', blank);
vi.mock('../draft-preview.vue', blank);
vi.mock('../org-picker.vue', blank);
vi.mock('../directory-grid.vue', () => ({
  default: { emits: ['edit'], name: 'DirectoryGrid', template: '<i />' },
}));
const dirty = vi.hoisted(() => ({ value: false }));
vi.mock('../../opm/user/list/user-business.vue', () => ({
  default: {
    data: () => ({ dirty: dirty.value }),
    emits: ['link'],
    name: 'UserBusiness',
    template: '<b data-testid="business" />',
  },
}));
// 两个新部件只留占位，记下入口被叫了几次。
const entry = vi.hoisted(() => ({ count: vi.fn(), open: vi.fn() }));
vi.mock('../../person-link/links-entry.vue', () => ({
  default: {
    emits: ['saved'],
    methods: entry,
    name: 'LinksEntry',
    template: '<b data-testid="links-entry" />',
  },
}));
vi.mock('../../person-link/link-submit.vue', () => ({
  default: {
    emits: ['close', 'view'],
    name: 'LinkSubmit',
    props: ['reason', 'userId'],
    template: '<b data-testid="submit-stub">{{ userId }} {{ reason }}</b>',
  },
}));

const load = vi.fn();
const row = { id: 12, status: 'NORMAL', username: 'sample-a', version: '3' };
// 与真实返回值同名，只打开用户维护需要的能力。
function directory(enterprise = true, failure = '') {
  const off = ['bookRole', 'business', 'canInspectAccess', 'canManage'];
  const flags = Object.fromEntries(off.map((key) => [key, ref(false)]));
  return {
    ...flags,
    branch: ref(),
    businessDay: ref(''),
    canReview: ref(false),
    clear: vi.fn(),
    definitions: ref(false),
    enterpriseUser: ref(enterprise),
    failure: ref(failure),
    has: () => false,
    history: ref(),
    keyword: ref(''),
    load,
    loading: ref(false),
    members: ref({ actor: 21, readable: false, writable: false }),
    observe: vi.fn(),
    options: ref({ org: [], permission: [], position: [], role: [], user: [] }),
    orgAccess: ref({}),
    page: ref(3),
    roleKind: ref(''),
    roleState: ref(''),
    roots: ref('0'),
    rows: ref([row]),
    scoped: ref(false),
    select: vi.fn(),
    size: ref(10),
    total: ref({ size: 1, text: '1' }),
    workspace: ref(false),
    writable: ref(true),
  };
}
async function open(resource: 'role' | 'user' = 'user') {
  const view = mount(DirectoryPage, {
    global: { stubs: { RouterLink: true } },
    props: { fields: { template: '<i />' }, resource },
  });
  await flushPromises();
  return view;
}
type Page = Awaited<ReturnType<typeof open>>;
// 打开用户详情，从里面点「对应员工」。
async function link(view: Page, reason = '') {
  view.getComponent({ name: 'DirectoryGrid' }).vm.$emit('edit', row);
  await flushPromises();
  view.getComponent({ name: 'UserBusiness' }).vm.$emit('link', reason);
  await flushPromises();
}
const stub = (view: Page) => view.find('[data-testid="submit-stub"]');
beforeEach(() => {
  vi.clearAllMocks();
  dirty.value = false;
  state.value = directory();
});

it('入口只在能维护用户的用户页出现，办过后按当前页回读', async () => {
  const view = await open();
  view.getComponent({ name: 'LinksEntry' }).vm.$emit('saved');
  expect(load).toHaveBeenLastCalledWith(3);
  view.unmount();
  for (const [kind, enterprise, failure] of [
    ['role', false, ''],
    ['user', false, ''],
    ['user', true, 'denied'],
  ] as const) {
    state.value = directory(enterprise, failure);
    const other = await open(kind);
    expect(other.find('[data-testid="links-entry"]').exists()).toBe(false);
    other.unmount();
  }
});

it('从用户详情转过去，先关详情再打开提交页，带上原因', async () => {
  const view = await open();
  await link(view, '登记的本人');
  expect(view.find('[data-testid="business"]').exists()).toBe(false);
  expect(stub(view).text()).toBe('12 登记的本人');
  view.unmount();
});

it('有没保存的修改先问。继续编辑就留在详情，放弃才转过去', async () => {
  dirty.value = true;
  const view = await open();
  await link(view);
  expect(stub(view).exists()).toBe(false);
  await view.get('[data-testid="drawer-continue"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="business"]').exists()).toBe(true);
  // 之后自己关掉详情，不能又跳到提交页。
  sheet.options.onOpenChange?.(false);
  await flushPromises();
  expect(stub(view).exists()).toBe(false);
  await link(view);
  await view.get('[data-testid="drawer-discard-confirm"]').trigger('click');
  await flushPromises();
  expect(stub(view).text()).toBe('12');
  view.unmount();
});

it('关掉提交页后重新计数，要看清单时直接打开', async () => {
  const view = await open();
  await link(view);
  view.getComponent({ name: 'LinkSubmit' }).vm.$emit('close');
  await flushPromises();
  expect(stub(view).exists()).toBe(false);
  expect(entry.count).toHaveBeenCalledOnce();
  await link(view);
  view.getComponent({ name: 'LinkSubmit' }).vm.$emit('view');
  await flushPromises();
  expect(stub(view).exists()).toBe(false);
  expect(entry.open).toHaveBeenCalledOnce();
  view.unmount();
});

it('失去权限时提交页一起关掉', async () => {
  const view = await open();
  await link(view);
  expect(stub(view).exists()).toBe(true);
  (state.value.enterpriseUser as { value: boolean }).value = false;
  await flushPromises();
  expect(stub(view).exists()).toBe(false);
  view.unmount();
});
