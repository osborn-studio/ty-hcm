// 在真实传输错误解包处验证只向人员页面保留重试秒数。
import { expect, it } from 'vitest';

import { RequestClient } from '../request-client';

// 错误中不转发文件、请求配置或其他头。
it('限流保留等待时间，普通请求沿用原契约', async () => {
  const client = new RequestClient();
  const data = { code: 429, reason: 'PER_BUSY' };
  const adapter = async () => {
    throw Object.assign(new Error('限流'), {
      response: { status: 429, data, headers: { 'retry-after': '17' } },
    });
  };
  // 同一错误在不同业务接口的可见字段不同。
  await expect(
    client.request('/admin/v1/my-entry/read', { adapter }),
  ).rejects.toEqual({ ...data, retryAfter: '17' });
  await expect(client.request('admin/v1/routes', { adapter })).rejects.toEqual(
    data,
  );
});
