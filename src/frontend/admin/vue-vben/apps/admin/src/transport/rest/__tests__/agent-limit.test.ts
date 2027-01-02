// 短码输错太多次时，页面要写明等多久，所以等待秒数不能丢。
import { expect, it, vi } from 'vitest';

import { RequestClient } from '../request-client';

/** 用真实拦截器，只替换网络。 */
function refuse(path: string, status: number) {
  const callbacks = {
    getToken: () => 'held',
    onError: vi.fn(),
    onReAuthenticate: vi.fn(async () => {}),
    refreshToken: vi.fn(async () => 'next'),
  };
  const data = { code: status, reason: 'AGENT_CODE_LIMITED' };
  // 模拟服务器拒绝，带一个不该传给页面的响应头。
  const headers = { 'retry-after': '540', 'x-other': 'hidden' };
  const adapter = async (config: unknown) => {
    throw Object.assign(new Error('refused'), {
      config,
      response: { data, headers, status },
    });
  };
  const rest = new RequestClient({}, callbacks);
  return { callbacks, sent: rest.request(path, { adapter } as never) };
}

// 开头有没有斜杠，都是这组接口。
it.each(['/admin/v1/agent-logins/view', 'admin/v1/agent-logins/decide'])(
  '%s 受限时只多带一个等待秒数',
  async (path) => {
    await expect(refuse(path, 429).sent).rejects.toEqual({
      code: 429,
      reason: 'AGENT_CODE_LIMITED',
      retryAfter: '540',
    });
  },
);

// 403 只说明原因，不能让现有登录退出。
it('返回 403 时保留现有登录', async () => {
  const { callbacks, sent } = refuse('/admin/v1/agent-logins/view', 403);
  await expect(sent).rejects.toMatchObject({ code: 403 });
  expect(callbacks.refreshToken).not.toHaveBeenCalled();
  expect(callbacks.onReAuthenticate).not.toHaveBeenCalled();
});

it('名称相近的地址不受影响', async () => {
  const { sent } = refuse('/admin/v1/agent-loginsx/view', 429);
  await expect(sent).rejects.not.toHaveProperty('retryAfter');
});
