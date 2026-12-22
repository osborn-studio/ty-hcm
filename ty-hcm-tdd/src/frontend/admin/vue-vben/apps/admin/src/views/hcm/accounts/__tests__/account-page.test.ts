// 页面入口只接纳当前用户的最新授权，提交后重新查询原页。
import { defineComponent, h } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Accounts from '../index.vue';

const state = vi.hoisted(() => ({
  list: vi.fn(),
  detail: vi.fn(),
  query: vi.fn(),
  close: vi.fn(),
  open: vi.fn(),
  remove: vi.fn(),
  access: {
    accessCodes: ['hcm:account:read', 'hcm:account:manage'],
    accessMenus: [],
    setAccessCodes: vi.fn(),
    setAccessMenus: vi.fn(),
  },
  user: { userInfo: { id: 1 }, setUserInfo: vi.fn() },
  row: {
    id: 9,
    status: 'NORMAL',
    username: 'member',
    personKey: '',
    version: '1',
  },
}));
vi.mock('@vben/locales', () => ({ $t: (k: string) => k }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => state.access,
  useUserStore: () => state.user,
}));
vi.mock('ant-design-vue', () => ({ notification: { success: vi.fn() } }));
vi.mock('#/api', () => ({
  useHcmAccounts: () => ({
    list: { mutateAsync: state.list },
    detail: { mutateAsync: state.detail },
  }),
  useHcmRoles: () => ({
    list: { mutateAsync: vi.fn().mockResolvedValue({ items: [] }) },
  }),
  PaginationQuery: vi.fn(),
}));
vi.mock('@vben/common-ui', () => ({
  Page: defineComponent({ template: '<div><slot/></div>' }),
  useVbenDrawer: () => [
    defineComponent({ template: '<aside><slot/></aside>' }),
    { open: state.open, close: state.close },
  ],
}));
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: () => [
    defineComponent({
      setup:
        (_, { slots }) =>
        () =>
          h('div', [
            slots['toolbar-tools']?.(),
            slots.actions?.({ row: state.row }),
          ]),
    }),
    { query: state.query, grid: { remove: state.remove } },
  ],
}));
vi.mock('../account-flow.vue', () => ({
  default: {
    name: 'Flow',
    props: ['action'],
    emits: ['saved', 'denied'],
    template: '<span>{{action}}</span>',
  },
}));
vi.mock('../account-summary.vue', () => ({
  default: { name: 'Summary', template: '<span>summary</span>' },
}));

/** 保留真实按钮点击语义，网格只承载待测入口。 */
function page() {
  return mount(Accounts, {
    global: {
      stubs: {
        'a-button': defineComponent({ template: '<button><slot/></button>' }),
        'a-tag': true,
      },
    },
  });
}
beforeEach(() => {
  vi.clearAllMocks();
  state.detail.mockResolvedValue(state.row);
});

// 确认后保留当前页码，详情依据服务端最新结果。
it('从新增进入编辑，受理后回读资源与当前页', async () => {
  const wrapper = page();
  await wrapper.get('[data-account="create"]').trigger('click');
  wrapper.getComponent({ name: 'Flow' }).vm.$emit('saved', 9);
  await flushPromises();
  expect(state.detail).toHaveBeenCalledWith(9);
  expect(state.query).toHaveBeenCalledOnce();
  wrapper.unmount();
});

// 无权继续访问时清除抽屉、列表和对应能力。
it('已打开的用户管理页面收到403后关闭抽屉且移除管理能力', async () => {
  const wrapper = page();
  state.detail.mockRejectedValueOnce({ code: 403 });
  await wrapper.get('[data-account="detail"]').trigger('click');
  await flushPromises();
  expect(state.access.setAccessCodes).toHaveBeenCalledWith([]);
  expect(state.remove).toHaveBeenCalled();
  expect(state.close).toHaveBeenCalled();
  wrapper.unmount();
});

// 只能从本次已核准且已关联的账号详情进入。
vi.mock('../../allocations/scope-editor.vue', () => ({
  default: {
    name: 'ScopeEditor',
    props: ['account'],
    template: '<span data-assigning>{{account.username}}</span>',
  },
}));
it('已关联成员可以办理独立范围，未关联不能进入', async () => {
  const w = page();
  await w.get('[data-account="detail"]').trigger('click');
  await flushPromises();
  expect(w.find('[data-account="assign"]').exists()).toBe(false);
  state.detail.mockResolvedValueOnce({ ...state.row, personKey: 'm1' });
  await w.get('[data-account="detail"]').trigger('click');
  await flushPromises();
  await w.get('[data-account="assign"]').trigger('click');
  expect(w.get('[data-assigning]').text()).toBe(state.row.username);
  w.unmount();
});

// 管理人操作从同一账号详情进入，立即交接后须退出旧管理视图。
vi.mock('../admin-coverage.vue', () => ({
  default: {
    name: 'Coverage',
    props: ['userId'],
    emits: ['released', 'saved'],
    template: '<div data-coverage>{{userId}}</div>',
  },
}));
it('列表显示账套风险，详情显示被选账号的管理时段', async () => {
  const w = page();
  expect(w.findAll('[data-coverage]')).toHaveLength(1);
  await w.get('[data-account="detail"]').trigger('click');
  await flushPromises();
  expect(w.findAll('[data-coverage]').map((v) => v.text())).toContain('9');
  w.unmount();
});

// 关联自己或交出本人管理权需要结束旧会话。
const session = vi.hoisted(() => ({ logout: vi.fn() }));
vi.mock('#/stores/authentication.store', () => ({
  useAuthStore: () => session,
}));
it('本人首绑成功后退出原会话，无须用失效身份回查', async () => {
  const w = page();
  state.detail.mockResolvedValueOnce({ ...state.row, id: 1 });
  await w.get('[data-account="detail"]').trigger('click');
  await flushPromises();
  await w.get('[data-account="BIND"]').trigger('click');
  w.getComponent({ name: 'Flow' }).vm.$emit('saved', 1);
  await flushPromises();
  expect(session.logout).toHaveBeenCalledWith(false);
  expect(state.detail).toHaveBeenCalledTimes(1);
  w.unmount();
});

// 确认后回查不应重新装入已关闭的详情面板。
it('保存后清空被选管理卡片，再次打开本人需重新取时段', async () => {
  const w = page();
  await w.get('[data-account="detail"]').trigger('click');
  await flushPromises();
  w.findAllComponents({ name: 'Coverage' })[1]?.vm.$emit('saved');
  await flushPromises();
  expect(state.detail).toHaveBeenCalledTimes(2);
  expect(w.findAll('[data-coverage]')).toHaveLength(1);
  await w.get('[data-account="detail"]').trigger('click');
  await flushPromises();
  expect(w.findAll('[data-coverage]')).toHaveLength(2);
  w.unmount();
});
