// 组织待办这一页：内容就是原来的工作台，话按组织变更说，换账套和失权照原规则清场。
import { nextTick, reactive } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import OrgDesk from '../index.vue';

const state = vi.hoisted(() => ({
  lang: 'zh-CN',
  session: {} as Record<string, any>,
}));
// 用页面自己的词条，只替换数字。
vi.mock('@vben/locales', () => ({
  useI18n: ({ messages }: any) => ({
    t: (key: string, values: Record<string, unknown> = {}) =>
      String(messages[state.lang][key] ?? `缺 ${key}`).replaceAll(
        /\{(\w+)\}/gu,
        (_, name) => String(values[name]),
      ),
  }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessCodes: ['hcm:books:enabled', 'directory:user:read'],
    accessMenus: [],
  }),
  useUserStore: () => ({ userInfo: { id: 7, realname: '虚构店长' } }),
}));
vi.mock('@vben/utils', () => ({ findMenuByPath: () => ({}) }));
vi.mock('#/views/hcm/home/personal-scopes.vue', () => ({
  default: { name: 'Scopes', template: '<p>范围</p>' },
}));
vi.mock('../../../access/my-access.vue', () => ({
  default: {
    emits: ['checked', 'failed', 'loading', 'lost'],
    name: 'Cases',
    template: '<p>可办事项</p>',
  },
}));
vi.mock('../../../workflow/workflow-desk.vue', () => ({
  default: {
    emits: ['checked', 'failed', 'loading', 'lost', 'zone'],
    name: 'Desk',
    props: ['bookId'],
    template: '<p>流程 {{ bookId }}</p>',
  },
}));
vi.mock('../../../books/use-books', () => ({
  useBooks: () => ({
    enabled: { __v_isRef: true, value: true },
    session: state.session,
  }),
}));

beforeEach(() => {
  sessionStorage.clear();
  state.lang = 'zh-CN';
  state.session = reactive({
    busy: false,
    items: [
      { id: '8', name: '虚构账套' },
      { id: '9', name: '虚构二账' },
    ],
    load: vi.fn(),
    state: { bookId: '8' },
  });
});

/** 打开页面，并让两块各报一次件数。 */
async function open(flow?: string, cases?: number) {
  const view = mount(OrgDesk, {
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

it('待办、我提交的、审批规则和可办事项都在这一页', async () => {
  const view = await open('2', 1);
  expect(view.get('h1').text()).toBe('2 件组织变更等你处理');
  expect(view.findAll('.os-slab')).toHaveLength(1);
  expect(view.findComponent({ name: 'Desk' }).props('bookId')).toBe('8');
  expect(view.findComponent({ name: 'Cases' }).exists()).toBe(true);
  // 用户和角色的快捷入口是工作台首页的内容，这里不重复。
  expect(view.find('[data-testid=shortcut-users]').exists()).toBe(false);
  expect(view.find('[data-testid=no-access]').exists()).toBe(false);
  view.unmount();
});

it.each([
  ['0', 0, '现在没有组织变更等你'],
  ['0', 3, '没有组织变更等你，有 3 件事可以办'],
  ['0', undefined, '没有组织变更等你处理'],
  [undefined, undefined, '正在读取等你的组织变更'],
])('待办 %s、可办 %s 时标题是「%s」', async (flow, cases, title) => {
  const view = await open(flow, cases);
  expect(view.get('h1').text()).toBe(title);
  view.unmount();
});

it('没读到时说清楚，不报零', async () => {
  const view = await open();
  view.findComponent({ name: 'Desk' }).vm.$emit('failed');
  await nextTick();
  expect(view.get('h1').text()).toBe('没有读到组织待办');
  view.unmount();
});

it('换账套后旧件数马上清空，按新账套重新读', async () => {
  const view = await open('2', 1);
  state.session.state.bookId = '9';
  await nextTick();
  expect(view.text()).not.toContain('2 件组织变更');
  expect(view.get('h1').text()).toBe('正在读取等你的组织变更');
  expect(view.findComponent({ name: 'Desk' }).props('bookId')).toBe('9');
  view.unmount();
});

it('权限变化时先核对，不再写件数', async () => {
  const view = await open('2', 1);
  view.findComponent({ name: 'Desk' }).vm.$emit('lost', 'changed');
  await nextTick();
  expect(view.get('h1').text()).toBe('权限有变化，先核对再办');
  expect(view.find('.os-slab').exists()).toBe(false);
  expect(state.session.load).toHaveBeenCalled();
  view.unmount();
});

it('英文也有同样几句话，没有缺词条', async () => {
  state.lang = 'en-US';
  const view = await open('2', 1);
  expect(view.get('h1').text()).toBe(
    'Organization requests waiting for you: 2',
  );
  expect(view.text()).not.toContain('缺 ');
  view.unmount();
});
