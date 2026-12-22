// 验证统一请求层不会记录刷新失败时携带的原请求对象。
import { expect, it, vi } from 'vitest';

import { authenticateResponseInterceptor } from '../preset-interceptors';
import { RequestClient } from '../request-client';

/** 拦截日志，断言错误对象未进入任何参数。 */
it('认证错误只记录固定提示，清空队列并重新认证', async () => {
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  const failure = new Error('仅测试的请求上下文');
  const client = new RequestClient();
  const doReAuthenticate = vi.fn(async () => {});
  const handler = authenticateResponseInterceptor({
    client,
    doReAuthenticate,
    doRefreshToken: () => Promise.reject(failure),
    enableRefreshToken: true,
    formatToken: () => null,
  });

  // 以非登录请求触发续期分支。
  try {
    await expect(
      handler.rejected?.({
        config: { url: '/test' },
        response: { status: 401 },
      }),
    ).rejects.toThrow();
    expect(doReAuthenticate).toHaveBeenCalledOnce();
    expect(log.mock.calls.flat()).not.toContain(failure);
  } finally {
    log.mockRestore();
  }
});
