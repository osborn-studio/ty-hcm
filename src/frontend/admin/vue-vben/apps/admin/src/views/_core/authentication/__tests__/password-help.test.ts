// 登录页和绑定页的忘记密码说明，以及用凭据设新密码的弹窗。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import PasswordHelp from '../password-help.vue';

const api = vi.hoisted(() => ({ use: vi.fn() }));
const toast = vi.hoisted(() => vi.fn());
// 文字用真实中文词条，接口和加密换成替身。
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/api/composables/password', () => ({
  selfPassword: { UsePasswordReset: api.use },
}));
vi.mock('#/stores/password', () => ({
  encryptPassword: (text: string) => `sealed(${text})`,
}));
// 弹窗直接画在原处，确定和取消都能点到。
vi.mock('ant-design-vue', async (load) => ({
  ...(await load<object>()),
  Modal: {
    emits: ['cancel', 'ok'],
    props: ['open', 'keyboard'],
    template: `<section v-if="open" :data-escape="keyboard"><slot />
      <button data-testid="ok" @click="$emit('ok')" />
      <button data-testid="cancel" @click="$emit('cancel')" /></section>`,
  },
  notification: { success: toast },
}));

const fresh = 'new-words-here'; // 测试用的新密码
let view: ReturnType<typeof mount>;
beforeEach(async () => {
  vi.resetAllMocks();
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  view = mount(PasswordHelp);
});
afterEach(() => view.unmount());

/** 打开弹窗，依次填登录名、凭据和两次新密码。 */
async function fill(...values: string[]) {
  await view.get('button').trigger('click');
  const inputs = view.findAll('input');
  for (const [i, value] of values.entries()) await inputs[i]?.setValue(value);
  await view.get('[data-testid="ok"]').trigger('click');
  await flushPromises();
}

it('写明找谁重置', () => {
  expect(view.text()).toContain('忘记密码，请找系统管理员当面重置。');
  expect(view.find('section').exists()).toBe(false);
});

it('设好后关闭弹窗，提示用新密码登录', async () => {
  api.use.mockResolvedValue({});
  await fill(' sample ', ' ABCD-EFGH ', fresh, fresh);
  expect(api.use).toHaveBeenCalledOnce();
  expect(api.use).toHaveBeenCalledWith({
    credential: 'ABCD-EFGH',
    newPassword: `sealed(${fresh})`,
    username: 'sample',
  });
  expect(toast).toHaveBeenCalledWith({
    description: '请用新密码登录。',
    message: '新密码已设好',
  });
  // 再打开时是空的。
  await view.get('button').trigger('click');
  for (const row of view.findAll('input')) expect(row.element.value).toBe('');
});

it.each([
  ['没有登录名', ['', 'ABCD', fresh, fresh], '请把内容填完整。'],
  ['密码太短', ['sample', 'ABCD', 'short', 'short'], '新密码太短或太长'],
  ['两次不一样', ['sample', 'ABCD', fresh, 'other'], '两次输入的新密码不一样'],
])('%s时不提交', async (_, values, text) => {
  await fill(...values);
  expect(view.get('[role="alert"]').text()).toContain(text);
  expect(api.use).not.toHaveBeenCalled();
});

// 服务器不说是哪一种，页面也不猜。
it('凭据不能用时说明原因，日志没有内容', async () => {
  const reason = 'PASSWORD_RESET_INVALID';
  api.use.mockRejectedValue({ code: 403, message: 'raw', reason });
  await fill('sample', 'ABCD', fresh, fresh);
  const text = view.get('[role="alert"]').text();
  expect(text).toContain('登录名或凭据不对，或者凭据已过期、已用过');
  expect(text).not.toContain('raw');
  const logs = JSON.stringify(vi.mocked(console.warn).mock.calls);
  expect(logs).toContain(reason);
  expect(logs).not.toMatch(/sample|ABCD|words-here/);
});

// 结果没收到时，凭据可能已经用掉。
it('没有收到结果时，说明先试新密码', async () => {
  api.use.mockRejectedValue({ code: 503, reason: 'PLAT_UNAVAILABLE' });
  await fill('sample', 'ABCD', fresh, fresh);
  expect(view.get('[role="alert"]').text()).toContain('请先用新密码登录');
});

it('取消后不保留填过的内容', async () => {
  api.use.mockRejectedValue({ code: 403, reason: 'PASSWORD_RESET_INVALID' });
  await fill('sample', 'ABCD', fresh, fresh);
  await view.get('[data-testid="cancel"]').trigger('click');
  await view.get('button').trigger('click');
  for (const row of view.findAll('input')) expect(row.element.value).toBe('');
  expect(view.find('[role="alert"]').exists()).toBe(false);
});

it('正在提交时按 Esc 不能关闭', async () => {
  api.use.mockReturnValue(new Promise(() => {}));
  await fill('sample', 'ABCD', fresh, fresh);
  expect(view.get('section').attributes('data-escape')).toBe('false');
});
