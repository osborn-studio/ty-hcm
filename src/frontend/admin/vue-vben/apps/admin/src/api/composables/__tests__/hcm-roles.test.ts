// 验证生成的 HCM 客户端沿用同一请求通道，并只提交可见的分页条件。
import { expect, it, vi } from 'vitest';

import { PaginationQuery } from '../../../transport/rest/pagination';
import { listHcmRoles } from '../hcm-roles';

const request = vi.hoisted(() => vi.fn());
vi.mock('../../../transport/rest', () => ({ requestApi: request }));

// 不允许表单直接指定企业或附加条件。
it('前端分页使用生成路由并且不会发送企业参数', async () => {
  request.mockResolvedValue({ items: [], total: '0' });
  await listHcmRoles(
    new PaginationQuery({
      paging: { page: 2, pageSize: 20 },
      formValues: { query: 'a b', tenantId: 99 },
    }),
  );
  expect(request).toHaveBeenCalledWith({
    body: null,
    method: 'GET',
    path: '/admin/v1/hcm/roles?page=2&pageSize=20&query=a%20b',
  });
});
