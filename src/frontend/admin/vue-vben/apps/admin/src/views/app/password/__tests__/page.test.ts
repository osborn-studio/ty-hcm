// 修改密码页：先在页面核对，再加密提交。改好后只清理本地登录，密码不留在页面和日志里。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import PasswordPage from '../index.vue';

const api = vi.hoisted(() => ({ change: vi.fn() }));
const auth = vi.hoisted(() => ({ leaveRevoked: vi.fn() }));
const toast = vi.hoisted(() => vi.fn());
// 文字用真实中文词条，接口、登录和加密换成替身。
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/api/composables/password', () => ({
  selfPassword: { ChangePassword: api.change },
}));
vi.mock('#/stores', () => ({ useAuthStore: () => auth }));
vi.mock('#/stores/password', () => ({
  encryptPassword: (text: string) => `sealed(${text})`,
}));
vi.mock('ant-design-vue', async (load) => ({
  ...(await load<object>()),
  notification: { success: toast },
}));

const old = 'old-words-here'; // 测试用的旧密码
const fresh = 'new-words-here'; // 测试用的新密码
let view: ReturnType<typeof mount>;
beforeEach(() => {
  vi.resetAllMocks();
  view = mount(PasswordPage);
});
afterEach(() => view.unmount());

/** 依次填三个格子并提交。 */
async function submit(...values: string[]) {
  const inputs = view.findAll('input');
  for (const [i, value] of values.entries()) await inputs[i]?.setValue(value);
  await view.get('form').trigger('submit');
  await flushPromises();
}

it('改好后清理本地登录，提交的是密文', async () => {
  api.change.mockResolvedValue({});
  await submit(old, fresh, fresh);
  expect(api.change).toHaveBeenCalledOnce();
  expect(api.change).toHaveBeenCalledWith({
    newPassword: `sealed(${fresh})`,
    oldPassword: `sealed(${old})`,
  });
  expect(auth.leaveRevoked).toHaveBeenCalledOnce();
  expect(toast).toHaveBeenCalledWith({
    description: '所有设备都要重新登录。',
    message: '密码已改好',
  });
});

// 与服务器同一套规则，页面先拦下，不占旧密码的次数。
it.each([
  ['没有填', [old, fresh, ''], '请把内容填完整。'],
  ['太短', [old, 'short', 'short'], '新密码太短或太长'],
  ['全是空格', [old, ' '.repeat(12), ' '.repeat(12)], '新密码太短或太长'],
  ['汉字按三字节算', [old, '密'.repeat(25), '密'.repeat(25)], '太短或太长'],
  ['两次不一样', [old, fresh, `${fresh}2`], '两次输入的新密码不一样'],
  ['和旧的一样', [old, old, old], '新密码不能和旧密码一样'],
])('%s时不提交', async (_, values, text) => {
  await submit(...values);
  expect(view.get('[role="alert"]').text()).toContain(text);
  expect(api.change).not.toHaveBeenCalled();
});

it('旧密码不对时说明原因，清空旧密码，留在本页', async () => {
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  api.change.mockRejectedValue({ code: 403, reason: 'PASSWORD_WRONG' });
  await submit(old, fresh, fresh);
  expect(view.get('[role="alert"]').text()).toBe('旧密码不对请重新输入。');
  expect(auth.leaveRevoked).not.toHaveBeenCalled();
  expect(view.findAll('input').map((row) => row.element.value)).toEqual([
    '',
    fresh,
    fresh,
  ]);
  // 日志只有原因码。
  expect(JSON.stringify(log.mock.calls)).not.toMatch(/words-here/);
});

it('受限时写明要等多久', async () => {
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  const reason = 'LOGIN_TOO_FREQUENT';
  api.change.mockRejectedValue({ code: 429, reason, retryAfter: '600' });
  await submit(old, fresh, fresh);
  expect(view.get('[role="alert"]').text()).toContain('请 10 分钟后再试。');
});

// 断网时可能已经改好，不能说没有改。
it('没有收到结果时，说明先试新密码', async () => {
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  api.change.mockRejectedValue({ code: 'ERR_NETWORK' });
  await submit(old, fresh, fresh);
  expect(view.get('[role="alert"]').text()).toContain('先试新密码');
});

it('正在提交时不能再点一次', async () => {
  api.change.mockReturnValue(new Promise(() => {}));
  await submit(old, fresh, fresh);
  await view.get('form').trigger('submit');
  expect(api.change).toHaveBeenCalledOnce();
});
