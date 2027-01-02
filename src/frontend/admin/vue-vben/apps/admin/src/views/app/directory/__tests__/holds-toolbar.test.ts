import { ref } from 'vue';

// 待核授权入口放在两处：账套模式的角色目录，以及可以办理个人授权的用户目录。目录读取失败时不出现。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import DirectoryPage from '../directory-page.vue';

// 目录数据只替换成固定状态，页面自身的工具栏和显示条件保持真实。
const state = vi.hoisted(() => ({ value: {} as Record<string, unknown> }));
vi.mock('../data', () => ({
  directoryEmptyMessage: () => 'empty',
  status: () => 0,
  useDirectory: () => state.value,
}));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    { template: '<div />' },
    { close: vi.fn(), open: vi.fn() },
  ],
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '', query: {} }) }));
vi.mock('#/stores/authentication.store', () => ({ useAuthStore: () => ({}) }));
vi.mock('#/api/composables/directory', () => ({ saveDirectory: vi.fn() }));
// 子表单和抽屉各有自己的测试，这里只保留入口的占位。
const blank = vi.hoisted(() => () => ({ default: { template: '<i />' } }));
vi.mock('../../access/access-drawer.vue', () => ({
  default: {
    emits: ['close'],
    name: 'AccessDrawer',
    template: '<b data-testid="access-stub" />',
  },
}));
vi.mock('../../opm/org_unit/approval-drawer.vue', blank);
vi.mock('../../opm/org_unit/org-panel.vue', blank);
vi.mock('../../opm/user/list/user-business.vue', blank);
vi.mock('../../permission/role/role-members.vue', blank);
vi.mock('../../permission/role/role-workspace.vue', () => ({
  default: { emits: ['close'], name: 'RoleWorkspace', template: '<b />' },
}));
vi.mock('../directory-grid.vue', () => ({
  default: {
    emits: ['definition', 'inspect'],
    name: 'DirectoryGrid',
    template: '<i />',
  },
}));
vi.mock('../directory-filters.vue', blank);
vi.mock('../draft-preview.vue', blank);
vi.mock('../drawer-discard.vue', blank);
vi.mock('../org-picker.vue', blank);
// 入口重新计数的次数。
const count = vi.hoisted(() => vi.fn());
vi.mock('../../access/holds-entry.vue', () => ({
  default: {
    emits: ['saved'],
    methods: { count },
    name: 'HoldsEntry',
    props: ['actor'],
    template: '<b data-testid="holds-entry">{{ actor }}</b>',
  },
}));

const load = vi.fn();
function directory(definitions: boolean, failure = '', inspect = false) {
  const flags = Object.fromEntries(
    ['bookRole', 'business', 'canInspectAccess', 'canManage', 'canReview'].map(
      (key) => [key, ref(false)],
    ),
  );
  // 与真实返回值同名，未列出的能力均关闭。
  return {
    ...flags,
    canInspectAccess: ref(inspect),
    branch: ref(),
    businessDay: ref(''),
    clear: vi.fn(),
    definitions: ref(definitions),
    enterpriseUser: ref(false),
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
    rows: ref([]),
    scoped: ref(false),
    select: vi.fn(),
    size: ref(10),
    total: ref({ size: 0, text: '0' }),
    workspace: ref(false),
    writable: ref(false),
  };
}
async function open(resource: 'role' | 'user') {
  const view = mount(DirectoryPage, {
    props: { fields: { template: '<i />' }, resource },
    global: { stubs: { RouterLink: true } },
  });
  await flushPromises();
  return view;
}
beforeEach(() => vi.clearAllMocks());

it('角色目录显示入口，办结后按当前页回读', async () => {
  state.value = directory(true);
  const view = await open('role');
  expect(view.get('header [data-testid="holds-entry"]').text()).toBe('21');
  load.mockClear();
  view.getComponent({ name: 'HoldsEntry' }).vm.$emit('saved');
  expect(load).toHaveBeenCalledWith(3);
  view.unmount();
});

// 个人授权在用户目录提交，核准也要能从同一页进入。
it('可以办理个人授权的用户目录也显示入口', async () => {
  state.value = directory(false, '', true);
  const view = await open('user');
  expect(view.get('header [data-testid="holds-entry"]').text()).toBe('21');
  view.unmount();
});

// 提交后申请才存下，关闭抽屉时重新计数，否则入口上的数量是旧的。
it.each([
  ['user', 'inspect', 'AccessDrawer'],
  ['role', 'definition', 'RoleWorkspace'],
] as const)('%s 目录关闭授权抽屉后重新计数', async (kind, event, name) => {
  state.value = directory(kind === 'role', '', kind === 'user');
  const row = { definition: {}, id: 7, status: 'ON', version: 1 };
  state.value.rows = ref([row]);
  const view = await open(kind);
  view.getComponent({ name: 'DirectoryGrid' }).vm.$emit(event, row);
  await flushPromises();
  expect(count).not.toHaveBeenCalled();
  view.getComponent({ name }).vm.$emit('close');
  await flushPromises();
  expect(count).toHaveBeenCalledTimes(1);
  view.unmount();
});

it.each([
  ['user', false, 'denied'],
  ['role', false, ''],
  ['role', true, 'denied'],
  ['user', false, ''],
] as const)('%s 目录条件不满足时不显示 %#', async (kind, ready, failure) => {
  state.value = directory(ready, failure);
  const view = await open(kind);
  expect(view.find('[data-testid="holds-entry"]').exists()).toBe(false);
  view.unmount();
});

// 「新增」要有维护权限，待核入口另外判断，两个按钮互不带出。
it('没有新增权限时只显示待核入口，没有待核条件时只显示新增', async () => {
  state.value = directory(true);
  const reader = await open('role');
  expect(reader.find('[data-testid="create"]').exists()).toBe(false);
  expect(reader.find('[data-testid="holds-entry"]').exists()).toBe(true);
  reader.unmount();
  state.value = { ...directory(false), writable: ref(true) };
  const writer = await open('user');
  expect(writer.find('[data-testid="create"]').exists()).toBe(true);
  expect(writer.find('[data-testid="holds-entry"]').exists()).toBe(false);
  writer.unmount();
});
