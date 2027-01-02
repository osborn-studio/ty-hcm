// 手机上清单换成两三行一条，动作和权限与电脑一致。
import { mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vitest';

import DirectoryGrid from '../directory-grid.vue';

const screen = vi.hoisted(() => ({ phone: true }));
vi.mock('@vueuse/core', async (original) => {
  const { ref } = await import('vue');
  return {
    ...(await original<typeof import('@vueuse/core')>()),
    useMediaQuery: () => ref(screen.phone),
  };
});
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('../business-actions.vue', () => ({
  default: { template: '<button data-testid="business">业务</button>' },
}));
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: () => [{ template: '<table />' }, {}],
}));

// 一名有组织没有岗位的用户。
const row = {
  id: 7,
  orgUnitIds: [1],
  positionIds: [],
  realname: '李店长',
  roleIds: [88],
  status: 'NORMAL',
  username: 'lead',
};
function list() {
  return mount(DirectoryGrid, {
    attachTo: document.body,
    props: {
      bookRole: false,
      business: true,
      definitions: false,
      has: () => true,
      inspectUser: true,
      members: false,
      options: {
        org: [{ id: 1, name: '一店' }],
        permission: [],
        position: [],
        role: [],
        user: [],
      },
      resource: 'user',
      rows: [row],
      writable: true,
    },
  });
}
afterEach(() => {
  screen.phone = true;
});

it('手机不画表格，一条写齐名称、状态、登录名和所属', () => {
  const view = list();
  expect(view.find('table').exists()).toBe(false);
  const item = view.get('ul > li');
  expect(item.get('[data-testid="directory-name"]').text()).toBe('李店长');
  expect(item.text()).toContain('on');
  expect(item.text()).toContain('lead');
  expect(item.text()).toContain('一店');
  // 没有岗位合成一句没有记录，有角色编号但读不到名字写没有读到。
  expect(item.text()).toContain('osOrg.noneOf');
  expect(item.text()).toContain('osOrg.unread');
  view.unmount();
});

it('只露编辑，点更多才看到权限详情，再点收起', async () => {
  const view = list();
  const more = view.get('[data-testid="row-more"]');
  const detail = view.get('[data-testid="access-detail"]');
  expect(more.attributes('aria-expanded')).toBe('false');
  expect(detail.isVisible()).toBe(false);
  await more.trigger('click');
  expect(more.attributes('aria-expanded')).toBe('true');
  expect(detail.isVisible()).toBe(true);
  await detail.trigger('click');
  expect(view.emitted('inspect')).toEqual([[row]]);
  // Esc 收起并把焦点还给「更多」。
  await detail.trigger('keydown', { key: 'Escape' });
  expect(detail.isVisible()).toBe(false);
  expect(document.activeElement).toBe(more.element);
  view.unmount();
});

it('清单刷新后这一行还在就保持展开，不在了才收起', async () => {
  const view = list();
  await view.get('[data-testid="row-more"]').trigger('click');
  await view.setProps({ rows: [{ ...row }] });
  expect(view.get('[data-testid="access-detail"]').isVisible()).toBe(true);
  // 换成别人以后再换回来，不会自己展开。
  await view.setProps({ rows: [{ ...row, id: 8 }] });
  await view.setProps({ rows: [row] });
  expect(view.get('[data-testid="access-detail"]').isVisible()).toBe(false);
  view.unmount();
});

it('电脑仍用表格', () => {
  screen.phone = false;
  const view = list();
  expect(view.find('table').exists()).toBe(true);
  expect(view.find('ul').exists()).toBe(false);
  view.unmount();
});
