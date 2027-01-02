// 旧工作台和授权范围换成公共样式后，标题、出错和空缺的说法要对。
import { flushPromises, mount } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { beforeEach, expect, it, vi } from 'vitest';

import Home from '../index.vue';
import PersonalScopes from '../personal-scopes.vue';

const mine = vi.hoisted(() => ({ mutateAsync: vi.fn() }));
vi.mock('#/api', () => ({ useHcmAllocations: () => ({ mine }) }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessCodes: ['hcm:role:read'],
    accessMenus: [{ path: '/hcm/roles' }],
  }),
  useUserStore: () => ({
    userInfo: {
      managementBookName: '虚构账套',
      managementState: 'ACTIVE',
      realname: '虚构管理员',
    },
  }),
}));
// 授权范围里用到的按钮由应用统一注册，这里补上。
const options = {
  global: {
    components: { AButton: Button },
    stubs: { RouterLink: { template: '<a><slot /></a>' } },
  },
};
beforeEach(() => {
  vi.clearAllMocks();
  mine.mutateAsync.mockResolvedValue({ items: [], total: '0' });
});

it('旧工作台只有一个主标题，账套和角色入口都在', async () => {
  const view = mount(Home, options);
  await flushPromises();
  expect(view.findAll('h1')).toHaveLength(1);
  expect(view.get('h1').text()).toBe('虚构管理员');
  expect(view.get('.os-facts').text()).toContain('虚构账套');
  expect(view.get('a').text()).toBe('hcm.home.roles');
  // 链接不再用写死的颜色类。
  expect(view.html()).not.toContain('text-primary');
  view.unmount();
});

it('授权范围没读到时用出错提醒，不显示条数', async () => {
  mine.mutateAsync.mockRejectedValue({ code: 503 });
  const view = mount(PersonalScopes, options);
  await flushPromises();
  expect(view.get('.os-notice-bad').text()).toBe('hcm.personal.failed');
  expect(view.find('[data-personal=count]').exists()).toBe(false);
  view.unmount();
});

it('授权范围缺日期时写没有记录，不画横线', async () => {
  const row = {
    dateFrom: '2027-01-01',
    itemId: 'store-read',
    itemName: '看本店资料',
    objectId: 'store-1',
    until: '2099-01-01T00:00:00+08:00',
  };
  mine.mutateAsync.mockResolvedValue({
    context: {
      bookId: '1',
      evaluatedAt: new Date().toISOString(),
      timeZone: 'Asia/Shanghai',
    },
    items: [row],
    total: '1',
  });
  const view = mount(PersonalScopes, options);
  await flushPromises();
  const text = view.get('[data-personal=row]').text();
  expect(text).toContain('os.none');
  expect(text).not.toContain('—');
  // 截止时间有值，照常显示。
  expect(view.get('[data-personal=until]').text()).toContain('2099-01-01');
  view.unmount();
});
