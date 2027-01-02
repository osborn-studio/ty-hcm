// 收多久、办多久由服务端定，页面不先断开，手机网络慢时照片才传得完。
import type { InternalAxiosRequestConfig } from 'axios';

import { expect, it } from 'vitest';

import { RequestClient } from '../request-client';

// 初始化方式与启动时相同，只换掉真正发请求的那一层。
it('上传和普通请求都没有页面自己的时限', async () => {
  const limits: (number | undefined)[] = [];
  const adapter = async (config: InternalAxiosRequestConfig) => {
    limits.push(config.timeout);
    return { config, data: {}, headers: {}, status: 200, statusText: 'OK' };
  };
  const client = new RequestClient(
    { baseURL: '' },
    {
      getToken: () => null,
      onReAuthenticate: async () => {},
      refreshToken: async () => '',
    },
  );
  const paths = [
    'admin/v1/enterprise-personnel/drafts/upload',
    'admin/v1/enterprise-personnel-opening/preview',
    'admin/v1/routes',
  ];
  for (const path of paths)
    await client.request(path, { adapter, method: 'POST' });
  // 0 表示不限时。
  expect(limits).toEqual([0, 0, 0]);
});
