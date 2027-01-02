// 绑定页。用真实表单，核对文字、提交内容和口令清空。
import { nextTick, ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import FeishuBind from '../feishu-bind.vue';

const flow = vi.hoisted(() => ({
  bind: vi.fn(),
  busy: undefined as unknown as { value: boolean },
  leave: vi.fn(),
  notice: undefined as unknown as { value: unknown },
  page: undefined as unknown as { value: unknown },
}));
const form = vi.hoisted(() => ({ setFieldValue: vi.fn() }));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/stores/feishu/login-flow', () => ({ useFeishuFlow: () => flow }));
// 共用登录表单另有使用，这里只核对传入的文字和取到的内容。
vi.mock('@vben/common-ui', async () => {
  const { h } = await import('vue');
  // 校验规则由共用表单执行，这里不需要真实规则。
  const z = { string: () => ({ min: () => ({}) }) };
  // 表单替身只显示标题区，记录收到的参数。
  return {
    AuthenticationLogin: {
      emits: ['submit'],
      expose: ['getFormApi'],
      methods: { getFormApi: () => form },
      // 只列出要核对的参数。
      name: 'AuthenticationLogin',
      props: ['formSchema', 'loading', 'submitButtonText', 'showRememberMe'],
      render(this: { $slots: Record<string, () => unknown> }) {
        return h('form', [this.$slots.title?.() as never]);
      },
    },
    VbenButton: { template: '<button><slot /></button>' },
    z,
  };
});
vi.mock('../my-entry-activation.vue', () => ({
  default: { template: '<div data-testid="activation" />' },
}));
// 忘记密码的说明另有测试。
vi.mock('../password-help.vue', () => ({
  default: { template: '<div data-testid="password-help" />' },
}));

// 每条都从刚打开的绑定页开始。
beforeEach(() => {
  vi.clearAllMocks();
  flow.busy = ref(false);
  flow.notice = ref();
  flow.page = ref({ attempts: 5, displayName: '示例甲', ticket: 't-1' });
});

/** 取到共用表单。 */
function show() {
  const view = mount(FeishuBind);
  const login = view.getComponent({ name: 'AuthenticationLogin' });
  return { login, view };
}

it('写明当前飞书身份、要做什么、找谁帮忙', () => {
  const { login, view } = show();
  const text = view.text();
  expect(text).toContain('当前飞书身份：示例甲');
  expect(text).toContain(
    '第一次使用，请输入你的 HR 账号和口令，完成绑定。以后在飞书里打开会直接进入。',
  );
  expect(text).toContain('没有 HR 账号，请联系 HR。');
  // 忘记密码只能当面重置。
  expect(view.find('[data-testid="password-help"]').exists()).toBe(true);
  // 页面不出现凭据，不提供「记住账号」。
  expect(view.html()).not.toContain('t-1');
  expect(login.props('showRememberMe')).toBe(false);
  expect(login.props('submitButtonText')).toBe('绑定并登录');
  // 待入职的人可以先激活账号再绑定。
  expect(view.find('[data-testid="activation"]').exists()).toBe(true);
});

// 加密在流程里做，页面只负责交出。
it('提交账号和口令', () => {
  const { login } = show();
  login.vm.$emit('submit', { password: 'typed', username: 'sample' });
  expect(flow.bind).toHaveBeenCalledWith({
    password: 'typed',
    username: 'sample',
  });
});

it('口令不对时说明剩余次数，清空口令，保留账号', async () => {
  // 服务器返回的剩余次数。
  const { view } = show();
  flow.notice.value = {
    attempts: 4,
    next: '还可以再试 4 次。',
    reason: 'FEISHU_BIND_REFUSED',
    title: '账号或口令不对',
  };
  await nextTick();
  expect(view.get('[role="alert"]').text()).toContain('账号或口令不对');
  expect(view.get('[role="alert"]').text()).toContain('还可以再试 4 次');
  expect(form.setFieldValue).toHaveBeenCalledOnce();
  expect(form.setFieldValue).toHaveBeenCalledWith('password', '', false);
});

// 不想绑定的人要有出路。
it('提交时显示处理中，也能改用口令登录', async () => {
  const { login, view } = show();
  flow.busy.value = true;
  await flushPromises();
  expect(login.props('loading')).toBe(true);
  const leave = view
    .findAll('button')
    .find((item) => item.text() === '用账号口令登录');
  await leave?.trigger('click');
  expect(flow.leave).toHaveBeenCalledOnce();
});
