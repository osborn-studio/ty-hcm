// 指定 HR 负责人校验人数、本人回避、原因和并发重读。
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { stewardCandidates, StewardSession } from '../steward-session';

const service = vi.hoisted(() => ({
  ReadStewards: vi.fn(),
  SetStewards: vi.fn(),
}));
const companyKey = 'company';

// 候选人只按目录有效状态和本人回避筛选，不从前端推断 HR 权限。
it('候选保留有效其他账号，不按角色名称过滤', () => {
  const rows = [
    { id: 1, realname: '本人', status: 'NORMAL' },
    { id: 2, realname: '人事甲', status: 'NORMAL' },
    { id: 3, realname: '其他角色', status: 'NORMAL' },
    { id: 4, realname: '停用', status: 'DISABLED' },
  ];
  expect(stewardCandidates(rows, 1).map((row) => row.id)).toEqual([2, 3]);
});

describe('负责人指定会话', () => {
  beforeEach(() => vi.resetAllMocks());

  it('首次至少两位，不能指定自己且必须写原因', async () => {
    service.ReadStewards.mockResolvedValue({ memberIds: [], version: '1' });
    const session = new StewardSession(service as never, 1);
    await session.read(companyKey);
    expect(session.validate()).toBe('minimum');
    session.memberIds = [2];
    expect(session.validate()).toBe('minimum');
    session.memberIds = [1, 2];
    expect(session.validate()).toBe('self');
    session.memberIds = [2, 2, 3];
    expect(session.validate()).toBe('duplicate');
    session.memberIds = [2, 3];
    expect(session.validate()).toBe('reason');
    session.reason = '分担资料权限维护';
    expect(session.validate()).toBe('');
  });

  it('保存沿用版本与请求号并回读补足提示', async () => {
    service.ReadStewards.mockResolvedValue({ memberIds: [2], version: '0007' });
    service.SetStewards.mockResolvedValue({
      memberIds: [2, 3],
      version: '0008',
      needsBackup: true,
    });
    const session = new StewardSession(service as never, 1);
    await session.read(companyKey);
    session.memberIds = [2, 3];
    session.reason = '增加复核人员';
    const requestKey = session.requestKey;
    await session.save(companyKey);
    expect(service.SetStewards).toHaveBeenCalledWith({
      companyKey,
      memberIds: [2, 3],
      expectedVersion: '0007',
      reason: '增加复核人员',
      requestKey,
      updateMask: 'memberIds',
    });
    expect(session.version).toBe('0008');
    expect(session.needsBackup).toBe(true);
  });

  it('并发冲突保留选择和原因，重新读取后再确认', async () => {
    service.ReadStewards.mockResolvedValue({ memberIds: [2, 3], version: '1' });
    const session = new StewardSession(service as never, 1);
    await session.read(companyKey);
    session.memberIds = [2, 4];
    session.reason = '调整分工';
    const requestKey = session.requestKey;
    service.SetStewards.mockRejectedValue({ code: 409 });
    service.ReadStewards.mockResolvedValue({ memberIds: [3, 4], version: '2' });
    await session.save(companyKey);
    expect(session.issue).toBe('conflict');
    expect(session.version).toBe('2');
    expect(session.memberIds).toEqual([2, 4]);
    expect(session.reason).toBe('调整分工');
    expect(session.requestKey).not.toBe(requestKey);
    expect(service.SetStewards).toHaveBeenCalledTimes(1);
  });
});
