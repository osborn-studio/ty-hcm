// 头像菜单里本人解绑。要再输一次口令。
import { defineComponent, h, ref } from 'vue';

import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { notification } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import FeishuUnlink from '../feishu-unlink.vue';
import { useSelfMenus } from '../shell/use-self-menus';

// 接口和登录仓库用替身。
const api = vi.hoisted(() => ({ UnbindFeishu: vi.fn(), app: vi.fn() }));
const auth = vi.hoisted(() => ({ leaveFeishu: vi.fn(), logout: vi.fn() }));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('@vben/icons', () => ({
  LockKeyhole: {},
  SquareTerminal: {},
  UserRoundPen: {},
}));
vi.mock('vue-router', () => ({ useRouter: () => ({ push: () => {} }) }));
// 没有开启 AI 工具。
vi.mock('#/api/composables/agent', () => ({
  agentAccess: { ListAgentTokens: async () => ({}) },
}));
vi.mock('#/api/composables/feishu', () => ({
  feishuLogin: api,
  readFeishuApp: api.app,
}));
vi.mock('#/stores', () => ({ useAuthStore: () => auth }));
vi.mock('#/stores/password', () => ({ encryptPassword: () => 'cipher' }));

const label = '解除飞书绑定'; // 修改密码总在菜单里，这里只看解绑
// 与外框相同的接法：菜单换成普通按钮，弹窗由菜单打开。
const Frame = defineComponent(() => {
  const unlink = ref<InstanceType<typeof FeishuUnlink>>();
  const menus = useSelfMenus(() => unlink.value?.open());
  return () =>
    h('div', [
      ...menus.value
        .filter((menu) => menu.text === label)
        .map((menu) =>
          h('button', { class: 'menu', onClick: menu.handler }, menu.text),
        ),
      h(FeishuUnlink, { ref: unlink }),
    ]);
});

const body = new DOMWrapper(document.body); // 弹窗在页面最外层
let view: ReturnType<typeof mount> | undefined;
let done = vi.spyOn(notification, 'success'); // 办成后的通知
beforeEach(() => {
  vi.clearAllMocks();
  api.app.mockResolvedValue('app-1');
  done = vi.spyOn(notification, 'success').mockImplementation(() => {});
});
afterEach(() => view?.unmount());

/** 显示外框。 */
async function show() {
  view = mount(Frame, { attachTo: document.body });
  await flushPromises();
  return view;
}
/** 从菜单打开弹窗并输入口令。 */
async function open(password: string) {
  const frame = await show();
  await frame.get('.menu').trigger('click');
  await flushPromises();
  await body.get('input[type="password"]').setValue(password);
}
/** 弹窗里的确认按钮。 */
const confirm = () => body.get('.ant-modal-footer .ant-btn-dangerous');

it('开启时头像菜单里有「解除飞书绑定」，关闭或查询失败时没有', async () => {
  await show();
  expect(view?.get('.menu').text()).toBe('解除飞书绑定');
  view?.unmount();
  api.app.mockResolvedValue(undefined);
  await show();
  expect(view?.find('.menu').exists()).toBe(false);
  view?.unmount();
  // 查询失败不影响外框。
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  api.app.mockRejectedValue(new Error('offline'));
  await show();
  expect(view?.find('.menu').exists()).toBe(false);
  log.mockRestore();
});

// 防止误点。
it('没有输入口令不能提交', async () => {
  await open('');
  expect(confirm().attributes('disabled')).toBeDefined();
});

it('口令加密后提交；当前登录来自飞书时退回登录页', async () => {
  api.UnbindFeishu.mockResolvedValue({ signedOut: true });
  await open('typed');
  await confirm().trigger('click');
  await flushPromises();
  expect(api.UnbindFeishu).toHaveBeenCalledWith({ password: 'cipher' });
  expect(auth.leaveFeishu).toHaveBeenCalledOnce();
  // 服务器已经收回登录，不再调用退出接口。
  expect(auth.logout).not.toHaveBeenCalled();
});

// 解绑只影响飞书登录。
it('当前登录来自口令时继续使用', async () => {
  api.UnbindFeishu.mockResolvedValue({ signedOut: false });
  await open('typed');
  await confirm().trigger('click');
  await flushPromises();
  expect(auth.leaveFeishu).not.toHaveBeenCalled();
  expect(done).toHaveBeenCalledWith({
    description: '下次在飞书打开要重新绑定。',
    message: '已解除飞书绑定',
  });
});

it.each([
  ['FEISHU_PASSWORD_WRONG', '口令不对'],
  ['FEISHU_NOT_BOUND', '没有绑定飞书'],
  // 403 只说明原因，不影响现有登录。
])('返回 %s 时说明原因并清空口令，不退出', async (reason, text) => {
  api.UnbindFeishu.mockRejectedValue({ code: 403, reason });
  await open('typed');
  await confirm().trigger('click');
  await flushPromises();
  expect(body.get('.ant-modal [role="alert"]').text()).toContain(text);
  const input = body.get('input[type="password"]').element;
  expect((input as HTMLInputElement).value).toBe('');
  expect(auth.leaveFeishu).not.toHaveBeenCalled();
});

// 口令错误有次数限制。
it('重复点击只提交一次，关闭后不留口令', async () => {
  let answer: (value: object) => void = () => {};
  api.UnbindFeishu.mockReturnValue(
    new Promise((resolve) => {
      answer = resolve;
    }),
  );
  await open('typed');
  await confirm().trigger('click');
  await confirm().trigger('click');
  expect(api.UnbindFeishu).toHaveBeenCalledOnce();
  answer({ signedOut: false });
  await flushPromises();
  // 再次打开时要重新输入。
  await view?.get('.menu').trigger('click');
  await flushPromises();
  const input = body.get('input[type="password"]').element;
  expect((input as HTMLInputElement).value).toBe('');
});
