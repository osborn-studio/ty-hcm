// 有人事待办的人单独看自己的授权范围：先核对账套，再用工作台同一块内容显示。
import { nextTick, reactive } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { pageName } from '#/layouts/shell/use-shell';
import enShell from '#/locales/langs/en-US/osShell.json';
import zhHcm from '#/locales/langs/zh-CN/hcm.json';
import zhShell from '#/locales/langs/zh-CN/osShell.json';

import MyScopes from '../index.vue';

/** 本人范围接口、账套会话和功能码。 */
const state = vi.hoisted(() => ({
  codes: ['hcm:books:enabled'],
  mine: vi.fn(),
  session: {} as Record<string, any>,
}));
const word = vi.hoisted(() => (key: string) => key);
vi.mock('@vben/locales', () => ({ $t: word }));
vi.mock('#/locales', () => ({ $t: word }));
vi.mock('#/api', () => ({
  useHcmAllocations: () => ({ mine: { mutateAsync: state.mine } }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({ accessCodes: state.codes, accessMenus: [] }),
  useUserStore: () => ({ userInfo: { id: 7, realname: '虚构经办人' } }),
}));
vi.mock('../../books/use-books', () => ({
  useBooks: () => ({
    enabled: { __v_isRef: true, value: true },
    session: state.session,
  }),
}));

const scope = {
  context: {
    bookId: '8',
    evaluatedAt: '2026-12-30T00:00:00Z',
    timeZone: 'Asia/Shanghai',
  },
  items: [
    {
      itemId: 'view',
      itemName: '花名册查看',
      objectId: 'store-1',
      objectName: '虚构一店',
      roleId: '3',
      roleName: '门店经办',
      until: '2026-12-31T10:00:00Z',
    },
  ],
  total: '1',
};

beforeEach(() => {
  state.codes = ['hcm:books:enabled'];
  state.mine.mockReset().mockResolvedValue(scope);
  state.session = reactive({
    busy: false,
    issue: '',
    items: [{ id: '8', name: '虚构账套' }],
    load: vi.fn(),
    state: { bookId: '8' },
  });
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});

/** 打开页面并等第一次读取结束。 */
async function open() {
  const view = mount(MyScopes, {
    global: {
      stubs: { AButton: { template: '<button><slot /></button>' } },
    },
  });
  await flushPromises();
  return view;
}

it('写明是谁、哪个账套，列出角色、事项和对象', async () => {
  const view = await open();
  expect(view.get('h1').text()).toBe('osShell.pages.scopes');
  expect(view.text()).toContain('虚构经办人');
  // 卡片写账套名，不把页面标题再写一遍。
  expect(view.get('h2').text()).toBe('虚构账套');
  for (const text of ['门店经办', '花名册查看', '虚构一店'])
    expect(view.text()).toContain(text);
  view.unmount();
});

it.each([
  ['账套还在读', () => (state.session.busy = true)],
  ['没有选账套', () => (state.session.state.bookId = '')],
  ['要先选账套', () => state.codes.push('hcm:books:required')],
  ['账套没读到', () => (state.session.issue = 'loadFailure')],
])('%s时不查范围，也不说没有范围', async (_name, arrange) => {
  arrange();
  const view = await open();
  expect(state.mine).not.toHaveBeenCalled();
  expect(view.text()).not.toContain('hcm.personal.empty');
  view.unmount();
});

it('账套没读到时可以重试', async () => {
  state.session.issue = 'loadFailure';
  const view = await open();
  await view.get('[data-testid="my-scopes-retry"]').trigger('click');
  expect(state.session.load.mock.calls).toEqual([[true]]);
  view.unmount();
});

it('权限变了自动核对一次账套，连续被拒不反复核对', async () => {
  state.mine.mockRejectedValue({ code: 403 });
  // 每次核对都像真的一样先清空，再放回原来的账套。
  state.session.load = vi.fn(async () => {
    state.session.busy = true;
    await nextTick();
    state.session.busy = false;
  });
  const view = await open();
  await flushPromises();
  expect(state.session.load.mock.calls).toEqual([[true]]);
  expect(state.mine).toHaveBeenCalledTimes(2);
  expect(view.text()).toContain('hcm.personal.changed');
  expect(view.find('[data-personal="row"]').exists()).toBe(false);
  view.unmount();
});

it('页面名称中英文都有，和工作台那一块同名', () => {
  const page = { name: 'osShell.pages.scopes', path: '/app/my-scopes' };
  expect(pageName(page)).toBe('osShell.pages.scopes');
  expect(zhShell.pages).toMatchObject({ scopes: zhHcm.personal.title });
  expect(enShell.pages).toMatchObject({ scopes: expect.any(String) });
});
