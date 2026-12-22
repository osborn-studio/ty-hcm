// 切换账套只取消先前批次的请求，后续请求使用新的信号。
import { expect, it, vi } from 'vitest';

import { releaseBookRequests, requestApi } from '../request-api';

// 只替代传输本身，专门覆盖适配层在服务端迟到响应时的行为。
const transport = vi.hoisted(() => ({ request: vi.fn() }));
vi.mock('../request-client', () => ({
  RequestClient: { getInstance: () => transport },
}));

it('切换后先前的响应和正在进行的订阅无效，下一批可正常读取', async () => {
  const input = { body: null, method: 'GET', path: '/example' };
  transport.request.mockResolvedValue('current');
  const old = requestApi(input);
  releaseBookRequests();
  await expect(old).rejects.toMatchObject({ name: 'AbortError' });
  await expect(requestApi(input)).resolves.toEqual('current');
  expect(transport.request.mock.calls[0]?.[1].signal.aborted).toBe(true);
  expect(transport.request.mock.calls[1]?.[1].signal.aborted).toBe(false);
});
