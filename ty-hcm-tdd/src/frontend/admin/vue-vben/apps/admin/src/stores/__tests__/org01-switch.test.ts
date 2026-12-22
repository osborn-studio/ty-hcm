// 切换后不允许迟到的旧请求参与认证和重放。
import { expect, it, vi } from 'vitest';

import { authenticateResponseInterceptor } from '../../transport/rest/preset-interceptors';
import { RequestClient } from '../../transport/rest/request-client';
import { BookEpoch, bookEpoch } from '../book-epoch';

// 仅替换传输和真实身份回调，验证拒绝时的副作用。
function interceptor() {
  const client = new RequestClient();
  const send = vi.spyOn(client, 'request').mockResolvedValue(undefined);
  const logout = vi.fn(async () => {});
  const renew = vi.fn(async () => 'next');
  const handler = authenticateResponseInterceptor({
    // 返回可观察的续期与登出回调。
    client,
    doReAuthenticate: logout,
    doRefreshToken: renew,
    enableRefreshToken: true,
    formatToken: () => null,
  });
  return { handler, logout, renew, send };
}

// 旧代次的错误即便从适配层漏回也不能影响当前账号。
it.each(['/admin/v1/me', '/admin/v1/refresh-token'])(
  '旧请求 %s 迟到 401 不续期、不重放、不误登出',
  async (url) => {
    const { handler, logout, renew, send } = interceptor();
    // 先中止原请求再注入旧回包。
    const obsolete = new AbortController();
    obsolete.abort();
    const error = {
      config: { signal: obsolete.signal, url },
      response: { status: 401 },
    };
    await expect(handler.rejected?.(error)).rejects.toBeDefined();
    expect(renew).not.toHaveBeenCalled();
    expect(send).not.toHaveBeenCalled();
    expect(logout).not.toHaveBeenCalled();
  },
);

// 两页读取相同已持久化的登录标记，凭据只由认证仓库持有。
it('切回同账也失效旧选择，续期只更换凭据代次', () => {
  const first = new BookEpoch('shared');
  first.login();
  const peer = new BookEpoch('shared');
  const initial = peer.capture();
  first.rotate();
  expect(peer.changed()).toBe('refresh');
  // 父窗口完成后，同账旧版本仍然过期。
  expect(peer.current(initial)).toBe(false);
  peer.sync();
  expect(peer.changed()).toBe('same');
  first.begin();
  expect(peer.changed()).toBe('pending');
  first.finish('2');
  first.begin();
  first.finish('1');
  expect(peer.changed()).toBe('selection');
  expect(peer.current(initial)).toBe(false);
});

// 失败回读确认后才允许原选择继续，退出后旧请求失效。
it('切换失败后可恢复，独立登录不变，失去共享状态时受限', () => {
  const first = new BookEpoch('groupA');
  first.login();
  const other = new BookEpoch('groupB');
  other.login();
  const old = first.capture();
  first.begin();
  // 服务复核通过方可继续原选择。
  first.resume();
  expect(first.current(old)).toBe(true);
  expect(other.changed()).toBe('same');
  localStorage.removeItem('groupA');
  expect(first.changed()).toBe('lost');
  expect(first.current(old)).toBe(false);
});

// 续期在进行时其他 401 会加入队列，切换后首项和队列都不能放行。
it('续期等待中切换，队列全拒绝，不重放、不误登出', async () => {
  const { handler, logout, renew, send } = interceptor();
  const scope = new AbortController();
  renew.mockImplementationOnce(async () => {
    await Promise.resolve();
    scope.abort();
    return 'obsolete';
  });
  const error = () => ({
    config: { signal: scope.signal, url: '/test', headers: {} },
    response: { status: 401 },
    // 首项和等待队列均不得跨代次继续。
  });
  const first = handler.rejected?.(error());
  const next = handler.rejected?.(error());
  const result = await Promise.allSettled([first, next]);
  expect(result.map((r) => r.status)).toEqual(['rejected', 'rejected']);
  expect(send).not.toHaveBeenCalled();
  expect(logout).not.toHaveBeenCalled();
});

// 不依赖浏览器的 abort，直接注入已过期的认证失败回调。
it.each([401, 403])(
  '旧轮换回来的 %s 归入取消，不影响当前会话',
  async (status) => {
    const { handler, logout, renew, send } = interceptor();
    const error = {
      config: { url: '/admin/v1/me', bookRotation: 'expired' },
      response: { status },
    };
    await expect(handler.rejected?.(error)).rejects.toMatchObject({
      // 失效请求不得触发身份处理。
      code: 'ERR_CANCELED',
    });
    expect(logout).not.toHaveBeenCalled();
    expect(renew).not.toHaveBeenCalled();
    expect(send).not.toHaveBeenCalled();
  },
);
// 同一选择发生真实版本变化，不中止信号；仅在传输末端注入回包。
it.each([200, 401, 403])('真实拦截链拒绝轮换前的 %s 回包', async (status) => {
  bookEpoch.login();
  const { client, renew, logout } = createProbe();
  let calls = 0;
  const result = probe(client, status, () => {
    calls++;
  });
  await expect(result).rejects.toMatchObject({ code: 'ERR_CANCELED' });
  expect(calls).toBe(1);
  expect(renew).not.toHaveBeenCalled();
  expect(logout).not.toHaveBeenCalled();
  bookEpoch.logout();
});

// 传输层回调使用实际拦截器。
function createProbe() {
  const renew = vi.fn(async () => 'new');
  const logout = vi.fn(async () => {});
  const client = new RequestClient(
    {},
    {
      getToken: () => null,
      refreshToken: renew,
      onReAuthenticate: logout,
    },
  );
  return { client, renew, logout };
}
// 取得请求配置后才轮换，保持原中止信号有效。
function probe(client: RequestClient, status: number, hit: () => void) {
  return client.request('/check', {
    adapter: async (config) => {
      hit();
      bookEpoch.rotate();
      // 服务端失败和成功使用同一份原请求配置。
      const response = {
        config,
        data: {},
        headers: {},
        status,
        statusText: 'test',
      };
      if (status !== 200)
        throw Object.assign(new Error('旧响应'), { config, response });
      return response;
    },
  });
}
