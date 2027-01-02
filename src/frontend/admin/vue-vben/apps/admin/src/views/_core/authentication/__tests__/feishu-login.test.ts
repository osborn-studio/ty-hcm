// 登录页上的飞书按钮。关闭或查询失败时不显示，口令登录不受影响。
import { ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { holdAuto, spendAuto } from '#/stores/feishu/auto-login';
import { takeLanding } from '#/stores/feishu/landing';

import FeishuLogin from '../feishu-login.vue';

// 流程和路由用替身，自动登录的判断用真实代码。
const api = vi.hoisted(() => ({ app: vi.fn() }));
const nav = vi.hoisted(() => ({
  replace: vi.fn(),
  route: { query: {} as Record<string, string> },
}));
const flow = vi.hoisted(() => ({
  cancel: vi.fn(),
  notice: undefined as unknown as { value: unknown },
  phase: undefined as unknown as { value: string },
  startBrowser: vi.fn(),
}));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
// 共用按钮会连带加载图标包，这里只保留「处理中不能点」的行为。
vi.mock('@vben/common-ui', () => ({
  VbenButton: {
    props: ['loading'],
    template: '<button :disabled="loading"><slot /></button>',
  },
}));
vi.mock('#/api/composables/feishu', () => ({ readFeishuApp: api.app }));
vi.mock('#/stores/feishu/login-flow', () => ({ useFeishuFlow: () => flow }));
vi.mock('vue-router', () => ({
  useRoute: () => nav.route,
  useRouter: () => nav,
}));

const inside = 'Mozilla/5.0 (iPhone) Mobile Lark/7.2.0'; // 虚构的飞书标识
let agent = vi.spyOn(navigator, 'userAgent', 'get');

// 默认是普通浏览器、飞书登录已开启。
beforeEach(() => {
  vi.clearAllMocks();
  sessionStorage.clear();
  localStorage.clear();
  takeLanding();
  nav.route.query = {};
  flow.notice = ref();
  flow.phase = ref('idle');
  api.app.mockResolvedValue('app-1');
  agent = vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Chrome/131');
});
afterEach(() => agent.mockRestore());

/** 打开登录页再离开。 */
async function visit() {
  const view = await show();
  view.unmount();
}

/** 显示登录页按钮并等状态返回。 */
async function show() {
  const view = mount(FeishuLogin);
  await flushPromises();
  return view;
}

it('开启时显示「用飞书登录」，点了走浏览器授权', async () => {
  nav.route.query = { redirect: '%2Fapp%2Fpersonnel' };
  const view = await show();
  expect(view.get('button').text()).toBe('用飞书登录');
  await view.get('button').trigger('click');
  expect(flow.startBrowser).toHaveBeenCalledWith('/app/personnel');
  // 普通浏览器从不自动登录。
  expect(nav.replace).not.toHaveBeenCalled();
  view.unmount();
});

// 地址可能是别人发来的。
it('要回到的页面在站外时不带', async () => {
  nav.route.query = { redirect: 'https%3A%2F%2Fevil.example.test' };
  const view = await show();
  await view.get('button').trigger('click');
  expect(flow.startBrowser).toHaveBeenCalledWith(undefined);
  view.unmount();
});

it('没有开启或查询失败时不显示，也不打扰', async () => {
  api.app.mockResolvedValue(undefined);
  const off = await show();
  expect(off.find('button').exists()).toBe(false);
  off.unmount();
  // 查询失败只记日志，不弹提示。
  api.app.mockRejectedValue({ reason: 'PLAT_UNAVAILABLE' });
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  const failed = await show();
  expect(failed.find('button').exists()).toBe(false);
  expect(failed.text()).toBe('');
  expect(log).toHaveBeenCalledOnce();
  log.mockRestore();
  failed.unmount();
});

// 登录失效时路由会带上原来的页面。
it('在飞书里登录失效后，自动试一次', async () => {
  agent.mockReturnValue(inside);
  nav.route.query = { redirect: '%2Fapp%2Fpersonnel' };
  const first = await show();
  expect(nav.replace).toHaveBeenCalledWith('/auth/feishu');
  expect(takeLanding()).toEqual({
    auto: true,
    kind: 'entry',
    target: '/app/personnel',
  });
  first.unmount();
  // 没有成功就回到登录页时，不再自动试。
  const second = await show();
  expect(nav.replace).toHaveBeenCalledOnce();
  second.unmount();
});

it('本人退出、刚失败过、有说明要看、没有开启时都不自动登录', async () => {
  agent.mockReturnValue(inside);
  holdAuto();
  await visit();
  localStorage.clear();
  // 入口刚失败过。
  spendAuto();
  await visit();
  sessionStorage.clear();
  flow.notice.value = { next: '', reason: 'FEISHU_BUSY', title: '' };
  await visit();
  // 卸载时说明已清掉。没有开启也不自动走。
  api.app.mockResolvedValue(undefined);
  await visit();
  expect(nav.replace).not.toHaveBeenCalled();
});

// 本人主动点，不受「不自动登录」限制。
it('在飞书里点按钮，走飞书客户端方式', async () => {
  agent.mockReturnValue(inside);
  holdAuto();
  const view = await show();
  await view.get('button').trigger('click');
  expect(flow.startBrowser).not.toHaveBeenCalled();
  expect(takeLanding()).toMatchObject({ auto: false, kind: 'entry' });
  expect(nav.replace).toHaveBeenCalledWith('/auth/feishu');
  view.unmount();
});

// 每次点击都会用掉一个校验值。
it('正在打开飞书时不能重复点', async () => {
  const view = await show();
  flow.phase.value = 'working';
  await flushPromises();
  expect(view.get('button').text()).toContain('正在打开飞书');
  await view.get('button').trigger('click');
  expect(flow.startBrowser).not.toHaveBeenCalled();
  view.unmount();
});

it('从授权页返回时恢复按钮', async () => {
  const view = await show();
  // 浏览器从缓存恢复页面时，按钮不能一直转。
  window.dispatchEvent(
    Object.assign(new Event('pageshow'), { persisted: true }),
  );
  // 离开登录页后不再监听。
  expect(flow.cancel).toHaveBeenCalledOnce();
  view.unmount();
  window.dispatchEvent(
    Object.assign(new Event('pageshow'), { persisted: true }),
  );
  expect(flow.cancel).toHaveBeenCalledOnce();
});

it('回到登录页时清掉没有用完的校验原文，离开时清掉说明', async () => {
  // 上一次去了授权页，但没有回来。
  sessionStorage.setItem(
    `${import.meta.env.VITE_APP_NAMESPACE}-feishu-attempt`,
    '{"state":"s-1","verifier":"v-1"}',
  );
  flow.notice.value = { next: '', reason: 'CANCELLED', title: '' };
  const view = await show();
  expect(JSON.stringify(sessionStorage)).not.toContain('v-1');
  // 登录成功后再退出，不能看到上一次的说明。
  expect(flow.notice.value).toBeDefined();
  view.unmount();
  expect(flow.notice.value).toBeUndefined();
});
