// 在统一传输边界核实实际生成方法、分页以及预览与确认的独立性。
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { enterpriseRoles, listDefinitions } from '../enterprise-roles';

const request = vi.hoisted(() => vi.fn());
vi.mock('../../../transport/rest', () => ({ requestApi: request }));

describe('按会话取得企业角色', () => {
  beforeEach(() => {
    request.mockReset();
  });

  it('分页合并后再筛选，不发送企业或账套参数', async () => {
    request
      .mockResolvedValueOnce({ items: [{ id: 6 }], total: '2' })
      .mockResolvedValueOnce({ items: [{ id: 7 }], total: '2' });
    expect(await listDefinitions(' 店长 ')).toEqual([{ id: 6 }, { id: 7 }]);
    expect(request).toHaveBeenLastCalledWith({
      method: 'GET',
      body: null,
      path: '/admin/v1/enterprise-roles?page=2&pageSize=100&query=%E5%BA%97%E9%95%BF',
    });
  });

  it('总数变化、缺页或编号重复则拒绝返回部分角色', async () => {
    for (const page of [
      { items: [], total: '2' },
      { items: [{ id: 1 }], total: '2' },
      { items: [{ id: 2 }], total: '3' },
    ]) {
      request
        .mockResolvedValueOnce({ items: [{ id: 1 }], total: '2' })
        .mockResolvedValueOnce(page);
      await expect(listDefinitions('')).rejects.toThrow();
    }
  });

  it('预览不会发确认请求，读取单一模板只传角色编号', async () => {
    request.mockResolvedValue({});
    await enterpriseRoles.ReadTemplate({ roleId: 9 });
    expect(request).toHaveBeenCalledWith({
      method: 'GET',
      body: null,
      path: '/admin/v1/enterprise-roles/template?roleId=9',
    });
    await enterpriseRoles.PreviewDefinition({
      action: 'CREATE',
      name: '店长',
      code: 'store:manager',
      description: '本店',
      expectedVersion: '0',
      guardVersion: undefined,
      id: 0,
      reason: '',
      requestKey: 'first',
    });
    expect(request).toHaveBeenCalledTimes(2);
    expect(request.mock.calls[1]?.[0].path).toBe(
      '/admin/v1/enterprise-roles/preview',
    );
  });
});
