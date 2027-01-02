// 角色和账号两个列表页：一个主标题，手机上一行写全，不左右滑动，没权限和没读到分开写。
import { defineComponent, h, nextTick, ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import Accounts from '../../accounts/index.vue';
import Roles from '../index.vue';

const mock = vi.hoisted(() => ({
  accounts: vi.fn(),
  codes: [] as string[],
  grid: undefined as any,
  phone: undefined as any,
  roles: vi.fn(),
  setGrid: vi.fn(),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessCodes: mock.codes,
    accessMenus: [],
    setAccessCodes: vi.fn(),
    setAccessMenus: vi.fn(),
  }),
  useUserStore: () => ({ setUserInfo: vi.fn(), userInfo: { id: 1 } }),
}));
vi.mock('@vueuse/core', async (load) => ({
  ...(await load<Record<string, unknown>>()),
  useMediaQuery: () => mock.phone,
}));
vi.mock('#/stores/authentication.store', () => ({
  useAuthStore: () => ({ logout: vi.fn() }),
}));
vi.mock('#/api', () => ({
  PaginationQuery: vi.fn(),
  useHcmAccounts: () => ({
    detail: { mutateAsync: vi.fn() },
    list: { mutateAsync: mock.accounts },
  }),
  useHcmRoles: () => ({ list: { mutateAsync: mock.roles } }),
}));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    defineComponent({ template: '<aside />' }),
    { close: vi.fn(), open: vi.fn() },
  ],
}));
// 抽屉里的办理组件各有自己的测试，这里换成空壳。
const shell = vi.hoisted(() => ({ default: { render: () => null } }));
vi.mock('../../accounts/account-flow.vue', () => shell);
vi.mock('../../accounts/account-summary.vue', () => shell);
vi.mock('../../accounts/admin-coverage.vue', () => shell);
vi.mock('../../allocations/scope-editor.vue', () => shell);
vi.mock('../role-editor.vue', () => shell);
// 表格只画出手机那一格，并记下传入的配置。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: (options: any) => {
    mock.grid = options.gridOptions;
    return [
      defineComponent({
        setup:
          (_, { slots }) =>
          () =>
            h('div', { 'data-grid': '' }, slots.card?.({ row: row() })),
      }),
      {
        grid: { remove: vi.fn() },
        query: vi.fn(),
        reload: vi.fn(),
        setGridOptions: mock.setGrid,
      },
    ];
  },
}));

/** 同时满足两个页面的虚构一行。 */
function row() {
  return {
    code: 'custom:8',
    description: '核对本店排班',
    id: 8,
    kind: 'CUSTOM',
    name: '激活经办',
    realname: '示例员工',
    roles: ['HR 专员'],
    state: 'ENABLED',
    status: 'NORMAL',
    username: 'demo',
    version: '4',
  };
}
/** 挂载页面，按钮只保留点击和文字。 */
function open(page: typeof Accounts | typeof Roles) {
  const button = defineComponent({ template: '<button><slot/></button>' });
  return mount(page, { global: { stubs: { 'a-button': button } } });
}
beforeEach(() => {
  vi.clearAllMocks();
  mock.codes = ['account', 'role'].flatMap((name) => [
    `hcm:${name}:read`,
    `hcm:${name}:manage`,
  ]);
  mock.phone = ref(false);
  mock.roles.mockResolvedValue({ items: [] });
});

describe.each([
  ['角色', Roles, 'hcm.role.title', 'hcm.action.CREATE', '激活经办'],
  [
    '账号',
    Accounts,
    'hcm.account.title',
    'hcm.account.action.CREATE',
    '示例员工',
  ],
] as const)('%s列表页', (_name, page, title, create, label) => {
  it('只有一个主标题，新增按钮在标题右边', () => {
    const view = open(page);
    expect(view.findAll('h1').map((item) => item.text())).toEqual([title]);
    expect(view.get('.os-page-actions').text()).toBe(create);
    expect(mock.grid.columns.length).toBeGreaterThan(5);
    view.unmount();
  });

  it('手机上只有一列，写全名称、状态和动作，转屏时跟着换', async () => {
    mock.phone.value = true;
    const view = open(page);
    expect(mock.grid.columns).toHaveLength(1);
    expect(mock.grid.showHeader).toBe(false);
    // 表格级的省略不关，行高会被固定，说明和动作都会被裁掉。
    expect(mock.grid.showOverflow).toBe(false);
    expect(view.get('[data-grid]').text()).toContain(label);
    expect(view.get('[data-grid] .os-status').classes()).toContain(
      'os-status-good',
    );
    expect(view.findAll('[data-grid] button').length).toBeGreaterThan(0);
    mock.phone.value = false;
    await nextTick();
    expect(mock.setGrid.mock.calls[0]?.[0].columns.length).toBeGreaterThan(5);
    expect(mock.setGrid.mock.calls[0]?.[0].showOverflow).toBe(true);
    view.unmount();
  });

  it('列表没读到可以重新读取，没有权限只说明原因', async () => {
    const view = open(page);
    const query = () =>
      mock.grid.proxyConfig.ajax.query(
        { page: { currentPage: 1, pageSize: 20 } },
        {},
      );
    mock.roles.mockRejectedValue({ code: 503 });
    mock.accounts.mockRejectedValue({ code: 503 });
    await query();
    await flushPromises();
    expect(view.get('.os-state-failed').attributes('role')).toBe('alert');
    expect(view.find('.os-page-actions').exists()).toBe(false);
    mock.roles.mockRejectedValue({ code: 403 });
    mock.accounts.mockRejectedValue({ code: 403 });
    await query();
    await flushPromises();
    expect(view.find('.os-state-denied').exists()).toBe(true);
    expect(view.find('.os-state-failed').exists()).toBe(false);
    view.unmount();
  });
});
