import { nextTick, reactive } from 'vue';

// 没有人事待办的人，工作台就是今日页：标题说现在的情况，最多一块蓝块，原有入口都在。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Workbench from '../index.vue';

/** 一段会话：账套、读取状态和功能码。 */
const state = vi.hoisted(() => ({
  codes: ['hcm:books:enabled'],
  session: {} as Record<string, any>,
}));
// 用页面自己的中文词条，只替换数字。
vi.mock('@vben/locales', () => ({
  useI18n: ({ messages }: any) => ({
    t: (key: string, values: Record<string, unknown> = {}) =>
      String(messages['zh-CN'][key] ?? key).replaceAll(
        /\{(\w+)\}/gu,
        (_, name) => String(values[name]),
      ),
  }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({ accessCodes: state.codes, accessMenus: [] }),
  useUserStore: () => ({ userInfo: { id: 7, realname: '虚构店长' } }),
}));
// 菜单全部开放，入口只由功能码决定。
vi.mock('@vben/utils', () => ({ findMenuByPath: () => ({}) }));
vi.mock('#/views/hcm/home/personal-scopes.vue', () => ({
  default: { name: 'Scopes', template: '<p>范围</p>' },
}));
vi.mock('../../access/my-access.vue', () => ({
  default: {
    emits: ['checked', 'failed', 'loading', 'lost'],
    name: 'Cases',
    template: '<p>事项</p>',
  },
}));
vi.mock('../../workflow/workflow-desk.vue', () => ({
  default: {
    emits: ['checked', 'failed', 'loading', 'lost', 'zone'],
    name: 'Desk',
    template: '<p>流程</p>',
  },
}));
vi.mock('../../books/use-books', () => ({
  useBooks: () => ({
    enabled: { __v_isRef: true, value: true },
    session: state.session,
  }),
}));

beforeEach(() => {
  sessionStorage.clear();
  state.codes = ['hcm:books:enabled'];
  state.session = reactive({
    busy: false,
    items: [{ id: '8', name: '虚构账套' }],
    load: vi.fn(),
    state: { bookId: '8' },
  });
});

/** 打开工作台，并让两块各报一次件数。不给件数表示还没读完。 */
async function open(flow?: string, cases?: number) {
  const view = mount(Workbench, {
    attachTo: document.body,
    global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } },
  });
  await flushPromises();
  if (cases !== undefined)
    view.findComponent({ name: 'Cases' }).vm.$emit('checked', cases);
  if (flow !== undefined)
    view.findComponent({ name: 'Desk' }).vm.$emit('checked', flow);
  await nextTick();
  return view;
}

it('有流程等我时标题写件数，蓝块只有一块，按钮把焦点带到流程待办', async () => {
  const view = await open('2', 1);
  expect(view.findAll('h1')).toHaveLength(1);
  expect(view.get('h1').text()).toBe('2 件流程等你处理');
  expect(view.findAll('.os-slab')).toHaveLength(1);
  await view.get('[data-testid=workbench-first]').trigger('click');
  // 焦点落在流程待办这一块上，键盘接着往下走。
  expect(document.activeElement?.textContent).toContain('流程');
  view.unmount();
});

it('没有流程等我时不放蓝块，只说还有几件可以办', async () => {
  const view = await open('0', 3);
  expect(view.get('h1').text()).toBe('没有流程等你，有 3 件事可以办');
  expect(view.find('.os-slab').exists()).toBe(false);
  expect(view.find('[data-testid=workbench-empty]').exists()).toBe(false);
  view.unmount();
});

it('两边都没有时说清现在没有事，主动复核还在', async () => {
  const view = await open('0', 0);
  expect(view.get('h1').text()).toBe('现在没有事等你');
  expect(view.get('[data-testid=workbench-empty]').text()).toContain(
    '当前没有可办事项或待办，可刷新核对',
  );
  await view.get('[data-testid=empty-review]').trigger('click');
  expect(state.session.load).toHaveBeenCalledWith(true);
  view.unmount();
});

it('没读完和没读到都不报零', async () => {
  const view = await open();
  expect(view.get('h1').text()).toBe('正在读取等你的事');
  // 流程这一块报告失败后，标题跟着改，不当成没有待办。
  view.findComponent({ name: 'Desk' }).vm.$emit('failed');
  await nextTick();
  expect(view.get('h1').text()).toBe('没有读到流程待办');
  expect(view.find('.os-slab').exists()).toBe(false);
  // 重读时回到读取中。
  view.findComponent({ name: 'Desk' }).vm.$emit('loading');
  await nextTick();
  expect(view.get('h1').text()).toBe('正在读取等你的事');
  view.unmount();
});

it('账套没读到时用出错提醒，并能主动复核', async () => {
  state.session.issue = 'failed';
  const view = await open();
  const notice = view.get('[data-testid=workbench-notice]');
  expect(notice.attributes('role')).toBe('alert');
  expect(notice.classes()).toContain('os-notice-bad');
  expect(notice.find('[data-testid=workbench-review]').exists()).toBe(true);
  expect(view.get('h1').text()).toBe('没有读到当前账套');
  view.unmount();
});

it('姓名、账套、授权范围和原有入口都保留', async () => {
  state.codes = ['hcm:books:enabled', 'directory:user:read'];
  const view = await open('0', 0);
  expect(view.get('header').text()).toContain('虚构店长');
  expect(view.get('[data-testid=workbench-book]').text()).toBe(
    '当前账套 · 虚构账套',
  );
  expect(view.get('[data-testid=workspace]').text()).toContain('范围');
  expect(view.find('[data-testid=shortcut-users]').exists()).toBe(true);
  expect(view.find('[data-testid=no-access]').exists()).toBe(false);
  view.unmount();
});

it('没有管理入口的人看到说明，页面不写死颜色', async () => {
  const view = await open('0', 0);
  const hint = '[data-testid=workspace] > div > span[data-testid=no-access]';
  expect(view.get(hint).text()).toContain('本账套未开放用户与角色管理');
  expect(view.html()).not.toMatch(/text-(?:amber|primary)/u);
  view.unmount();
});
