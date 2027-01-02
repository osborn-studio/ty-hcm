// 飞书处理页。任何时候都能改用口令，不会停在空白或一直转。
import { ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { holdAuto } from '#/stores/feishu/auto-login';
import { offerEntry, takeLanding } from '#/stores/feishu/landing';

import FeishuEntry from '../feishu-entry.vue';

// 流程用替身，只看页面怎么选。
const nav = vi.hoisted(() => ({ replace: vi.fn() }));
const flow = vi.hoisted(() => ({
  cancel: vi.fn(),
  land: vi.fn(),
  leave: vi.fn(),
  notice: undefined as unknown as { value: unknown },
  page: undefined as unknown as { value: unknown },
  phase: undefined as unknown as { value: string },
}));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
// 共用按钮会连带加载图标包，这里只保留「处理中不能点」的行为。
vi.mock('@vben/common-ui', () => ({
  VbenButton: {
    props: ['loading'],
    template: '<button :disabled="loading"><slot /></button>',
  },
}));
vi.mock('#/stores/feishu/login-flow', () => ({ useFeishuFlow: () => flow }));
vi.mock('vue-router', () => ({ useRouter: () => nav }));
// 绑定页另有测试，这里只看有没有显示。
vi.mock('../feishu-bind.vue', () => ({
  default: { template: '<div data-testid="bind" />' },
}));

let agent = vi.spyOn(navigator, 'userAgent', 'get');
// 默认在飞书里打开。
beforeEach(() => {
  vi.clearAllMocks();
  sessionStorage.clear();
  localStorage.clear();
  takeLanding();
  flow.notice = ref();
  flow.page = ref();
  flow.phase = ref('working');
  agent = vi
    .spyOn(navigator, 'userAgent', 'get')
    .mockReturnValue('Mozilla/5.0 Lark/7.2.0');
});
afterEach(() => agent.mockRestore());

// 内容来自启动时取出的地址。
it('取出启动时留下的内容，只处理一次', () => {
  offerEntry({ auto: false, target: '/app/x' });
  const view = mount(FeishuEntry);
  expect(flow.land).toHaveBeenCalledOnce();
  expect(flow.land).toHaveBeenCalledWith({
    auto: false,
    kind: 'entry',
    target: '/app/x',
  });
  expect(takeLanding()).toBeUndefined();
  // 离开时停掉，绑定凭据不留在内存里。
  view.unmount();
  expect(flow.cancel).toHaveBeenCalledOnce();
});

it('普通浏览器打开飞书入口，直接去登录页', () => {
  agent.mockReturnValue('Chrome/131');
  offerEntry({ auto: false });
  const view = mount(FeishuEntry);
  // 不进入飞书流程，也就不会加载飞书脚本。
  expect(flow.land).not.toHaveBeenCalled();
  expect(nav.replace).toHaveBeenCalledWith('/auth/login');
  view.unmount();
});

// 刷新后内存里的内容已经没有了。
it('在飞书里刷新处理页，按自动登录试一次，再刷新去登录页', () => {
  mount(FeishuEntry).unmount();
  expect(flow.land).toHaveBeenCalledWith({ auto: true, kind: 'entry' });
  mount(FeishuEntry).unmount();
  expect(flow.land).toHaveBeenCalledOnce();
  expect(nav.replace).toHaveBeenCalledWith('/auth/login');
});

// 共用手机时尤其重要。
it('本人退出后按返回键，不会再次登录', () => {
  holdAuto();
  mount(FeishuEntry).unmount();
  expect(flow.land).not.toHaveBeenCalled();
  expect(nav.replace).toHaveBeenCalledWith('/auth/login');
});

// 网络慢时本人会停在这里。
it('处理中说明在做什么，随时能改用口令', async () => {
  offerEntry({ auto: false });
  const view = mount(FeishuEntry);
  expect(view.text()).toContain('正在用飞书登录');
  expect(view.find('[role="status"]').exists()).toBe(true);
  const button = view.get('button');
  expect(button.text()).toBe('用账号口令登录');
  await button.trigger('click');
  expect(flow.leave).toHaveBeenCalledOnce();
  view.unmount();
});

it('没有完成且设备上还有登录时，由本人选', async () => {
  offerEntry({ auto: false });
  const view = mount(FeishuEntry);
  // 流程没有完成，但设备上有登录。
  flow.phase.value = 'held';
  flow.notice.value = {
    next: '请联系管理员。',
    reason: 'FEISHU_TENANT_MISMATCH',
    title: '这个应用只供本公司使用',
  };
  await flushPromises();
  expect(view.get('[role="alert"]').text()).toContain('只供本公司使用');
  const [keep, leave] = view.findAll('button');
  // 继续使用时由路由守卫带到首页。
  expect(keep?.text()).toBe('继续使用当前登录');
  await keep?.trigger('click');
  expect(nav.replace).toHaveBeenCalledWith('/auth/login');
  expect(leave?.text()).toBe('退出当前登录');
  await leave?.trigger('click');
  expect(flow.leave).toHaveBeenCalledOnce();
  view.unmount();
});

// 绑定页接管整个处理页。
it('没有绑定时显示绑定页', async () => {
  offerEntry({ auto: false });
  const view = mount(FeishuEntry);
  flow.phase.value = 'bind';
  await flushPromises();
  expect(view.find('[data-testid="bind"]').exists()).toBe(true);
  expect(view.text()).not.toContain('正在用飞书登录');
  view.unmount();
});
