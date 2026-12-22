// 拒绝从页面夹带管理账套以及审批字段，使用登录态核对。
import { expect, it, vi } from 'vitest';

import { useHcmAdministration } from '../hcm-administration';

const client = vi.hoisted(() => ({
  GetAdminStatus: vi.fn(),
  PreviewAdmin: vi.fn(),
  ChangeAdmin: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { hcmPlatform: client } }));
it('只传当前操作需要的标识及配置', async () => {
  const api = useHcmAdministration();
  const cmd = {
    action: 'ADD',
    userId: 9,
    ticket: 't',
    requestKey: 'a',
    bookId: 2,
  };
  await api.read(9);
  await api.change(cmd);
  expect(client.GetAdminStatus).toHaveBeenCalledWith({ userId: 9 });
  expect(client.ChangeAdmin).toHaveBeenCalledWith({
    action: 'ADD',
    userId: 9,
    ticket: 't',
    requestKey: 'a',
  });
});
it('预览不接受页面指定原管理人或核准编号', async () => {
  const api = useHcmAdministration();
  const inScope = {
    action: 'ADD',
    reason: '交接',
    userId: 9,
    from: undefined,
    until: '2099-01-01T00:00:00Z',
    guardVersion: '1',
    requestKey: 'k',
  };
  const data = { ...inScope, actorId: 3, approval: 'x' };
  await api.preview(data);
  expect(client.PreviewAdmin).toHaveBeenCalledWith(inScope);
});
