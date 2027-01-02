// 飞书的拒绝是 403。不能触发续期，也不能让现有登录退出。
import { expect, it, vi } from 'vitest';

import { RequestClient } from '../request-client';

// 用真实拦截器，只替换网络。
function client(status: number, data: object, headers = {}) {
  const callbacks = {
    getToken: () => 'held',
    onError: vi.fn(),
    onReAuthenticate: vi.fn(async () => {}),
    refreshToken: vi.fn(async () => 'next'),
  };
  // 模拟服务器拒绝。
  const adapter = async (config: unknown) => {
    throw Object.assign(new Error('refused'), {
      config,
      response: { data, headers, status },
    });
  };
  return { adapter, callbacks, rest: new RequestClient({}, callbacks) };
}

it.each([
  ['login', 'FEISHU_ACCOUNT_UNAVAILABLE'],
  ['bind', 'FEISHU_BIND_REFUSED'],
  ['unbind', 'FEISHU_PASSWORD_WRONG'],
  // 三个接口都可能在已登录时调用。
])('飞书 %s 返回 403 时保留现有登录', async (path, reason) => {
  const { adapter, callbacks, rest } = client(403, { code: 403, reason });
  await expect(
    rest.request(`/admin/v1/feishu/${path}`, { adapter } as never),
  ).rejects.toMatchObject({ reason });
  // 两个回调都会影响当前登录，一次都不能调用。
  expect(callbacks.refreshToken).not.toHaveBeenCalled();
  expect(callbacks.onReAuthenticate).not.toHaveBeenCalled();
});

it.each(['admin/v1/login', '/admin/v1/feishu/bind', '/admin/v1/feishu/unbind'])(
  '%s 受限时保留等待秒数',
  async (path) => {
    const data = { code: 429, reason: 'LOGIN_TOO_FREQUENT' };
    const { adapter, rest } = client(429, data, { 'retry-after': '90' });
    // 只多带一个等待时间，不透传其他响应头。
    await expect(rest.request(path, { adapter } as never)).rejects.toEqual({
      ...data,
      retryAfter: '90',
    });
  },
);
