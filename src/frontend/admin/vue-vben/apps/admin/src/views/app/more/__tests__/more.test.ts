// 手机「更多」页：本人的两页、AI 工具、修改密码和解除飞书绑定放在一起，没开启的不出现。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { forgetTools } from '#/stores/agent/tools';

import More from '../index.vue';

const api = vi.hoisted(() => ({ app: vi.fn(), list: vi.fn() }));
const nav = vi.hoisted(() => ({ push: vi.fn() }));
const open = vi.hoisted(() => vi.fn()); // 打开解绑弹窗
const pages = vi.hoisted(() => ({ value: [] as string[] }));
vi.mock('#/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('@vben/icons', () => ({
  LockKeyhole: {},
  SquareTerminal: {},
  UserRoundPen: {},
}));
vi.mock('#/api/composables/agent', () => ({
  agentAccess: { ListAgentTokens: api.list },
}));
vi.mock('#/api/composables/feishu', () => ({ readFeishuApp: api.app }));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/app/more' }),
  useRouter: () => ({ getRoutes: () => [], push: nav.push }),
}));
// 菜单、明暗和语言只给页面要用的部分。
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessCodes: [],
    accessMenus: pages.value.map((path) => ({ name: path, path })),
  }),
}));
vi.mock('#/layouts/shell/use-display', () => ({
  useDisplay: () => ({ locale: 'zh-CN', mode: 'light' }),
}));
vi.mock('#/layouts/feishu-unlink.vue', () => ({
  default: {
    expose: ['open'],
    methods: { open },
    template: '<i data-testid="unlink" />',
  },
}));

beforeEach(() => {
  vi.resetAllMocks();
  forgetTools();
  // 五个入口放满的经办 HR。
  pages.value = [
    '/app/today',
    '/app/personnel',
    '/app/personnel/entry',
    '/app/personnel/move',
    '/app/workbench/pending',
    // 下面几页放不下。
    '/app/roles/personnel-fields',
    '/app/my-profile',
    '/app/more',
  ];
});

/** 显示页面，返回一块里每一行的文字。 */
async function rows(title: string) {
  const view = mount(More, {
    global: {
      stubs: { RouterLink: { props: ['to'], template: '<a><slot /></a>' } },
    },
  });
  await flushPromises();
  const card = view
    .findAll('section')
    .find((item) => item.find('h2').text() === title);
  return { card, names: card?.findAll('li').map((item) => item.text()), view };
}

it('「我的」里有本人的页面和头像菜单里的几项', async () => {
  api.app.mockResolvedValue('app-1');
  api.list.mockResolvedValue({ enabled: true });
  const { card, names } = await rows('osShell.nav.self');
  expect(names).toEqual([
    'osShell.pages.myProfile',
    'AI 工具',
    '修改密码',
    '解除飞书绑定',
  ]);
  const [tools, password, unlink] = card?.findAll('button') ?? [];
  await tools?.trigger('click');
  expect(nav.push).toHaveBeenCalledWith('/app/ai-tools');
  await password?.trigger('click');
  expect(nav.push).toHaveBeenLastCalledWith('/app/password');
  await unlink?.trigger('click');
  expect(open).toHaveBeenCalledOnce();
});

it('两项都没开启时只剩本人的页面和修改密码，其他页面不重复列', async () => {
  api.app.mockResolvedValue(undefined);
  api.list.mockResolvedValue({});
  const mine = await rows('osShell.nav.self');
  expect(mine.names).toEqual(['osShell.pages.myProfile', '修改密码']);
  const others = await rows('osShell.more.pages');
  expect(others.names).toEqual(['osShell.pages.fields']);
});

// 改密码不看任何开关，所以「我的」总在。
it('本人的页面已在底栏时，「我的」里只有修改密码', async () => {
  pages.value = ['/app/workbench', '/app/my-profile', '/app/more'];
  api.app.mockResolvedValue(undefined);
  api.list.mockResolvedValue({});
  const { names } = await rows('osShell.nav.self');
  expect(names).toEqual(['修改密码']);
});
