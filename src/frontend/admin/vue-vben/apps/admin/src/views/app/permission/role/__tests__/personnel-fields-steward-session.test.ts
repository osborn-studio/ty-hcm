// 指定 HR 负责人校验人数、本人回避、原因和并发重读。
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { stewardCandidates, StewardSession } from '../steward-session';

// 使用实际错误分类与提示，词条保留键供用例逐项断言。
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel')),
  ...(await import('../../../../../api/composables/personnel-command')),
}));

const service = vi.hoisted(() => ({
  ReadStewards: vi.fn(),
  SetStewards: vi.fn(),
}));
const companyKey = 'company';

// 候选人只按目录有效状态和本人回避筛选，不从前端推断 HR 权限。
it('候选保留有效其他账号，不按角色名称过滤', () => {
  const rows = [
    { memberId: 1, name: '本人', store: '甲店' },
    { memberId: 2, name: '人事甲', store: '甲店' },
    { memberId: 3, name: '其他角色', store: '乙店' },
    { memberId: 4, name: '停用', store: '丙店' },
  ];
  expect(stewardCandidates(rows, 1).map((row) => row.memberId)).toEqual([
    2, 3, 4,
  ]);
});

it('目录只取可指定公司，现任候选和指定记录保留中文姓名', async () => {
  const companies = [{ companyKey, name: '合成公司', stores: [] }];
  const candidates = [{ memberId: 2, name: '人事甲', store: '甲店' }];
  const history = [
    {
      companyKey,
      companyName: '合成公司',
      actorId: 9,
      actorName: '系统管理员',
      changedAt: '2026-12-28T10:00:00+08:00',
      reason: '初次指定',
      added: candidates,
      removed: [],
    },
  ];
  service.ReadStewards.mockResolvedValue({ companies, candidates, history });
  const session = new StewardSession(service as never, 1);
  await session.readCatalog();
  expect(service.ReadStewards).toHaveBeenCalledWith({ catalogOnly: true });
  expect(session.companies).toEqual(companies);
  expect(session.candidates).toEqual(candidates);
  expect(session.history).toEqual(history);
});

describe('负责人指定会话', () => {
  beforeEach(() => vi.resetAllMocks());

  it.each([
    [400, 'personnel.error400'],
    [403, 'personnel.denied'],
    [503, 'personnel.unknown'],
    [undefined, 'personnel.unknown'],
  ] as const)('保存失败 %s 按实际原因提示并保留草稿', async (code, key) => {
    const session = new StewardSession(service as never, 1);
    session.memberIds = [2, 3];
    session.reason = '调整分工';
    const error = { code };
    service.SetStewards.mockRejectedValue(error);
    const failure = await session.save(companyKey);
    expect(failure).toBe(error);
    expect(session.memberIds).toEqual([2, 3]);
    expect(session.issue).toBe(
      key === 'personnel.unknown' ? 'unknown' : 'rejected',
    );
    expect(session.saveMessage).toBe(key);
  });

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
    service.ReadStewards.mockResolvedValue({
      current: [{ memberId: 2, name: '人事甲', store: '甲店' }],
      version: '0007',
    });
    service.SetStewards.mockResolvedValue({
      current: [
        { memberId: 2, name: '人事甲', store: '甲店' },
        { memberId: 3, name: '人事乙', store: '乙店' },
      ],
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

  it('快速切换公司时丢弃旧负责人名单', async () => {
    const session = new StewardSession(service as never, 1);
    let acceptFirst: ((value: any) => void) | undefined;
    let acceptSecond: ((value: any) => void) | undefined;
    service.ReadStewards.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          acceptFirst = resolve;
        }),
    ).mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          acceptSecond = resolve;
        }),
    );
    const first = session.read('first');
    const second = session.read('second');
    acceptSecond?.({
      current: [{ memberId: 3, name: '新公司', store: '乙店' }],
      version: 'second',
    });
    await second;
    acceptFirst?.({
      current: [{ memberId: 2, name: '旧公司', store: '甲店' }],
      version: 'first',
    });
    await first;
    expect(session.version).toBe('second');
    expect(session.current[0]?.name).toBe('新公司');
  });

  it('并发冲突保留选择和原因，重新读取后再确认', async () => {
    service.ReadStewards.mockResolvedValue({
      current: [
        { memberId: 2, name: '人事甲', store: '甲店' },
        { memberId: 3, name: '人事乙', store: '乙店' },
      ],
      version: '1',
    });
    const session = new StewardSession(service as never, 1);
    await session.read(companyKey);
    session.memberIds = [2, 4];
    session.reason = '调整分工';
    const requestKey = session.requestKey;
    service.SetStewards.mockRejectedValue({ code: 409 });
    service.ReadStewards.mockResolvedValue({
      current: [
        { memberId: 3, name: '人事乙', store: '乙店' },
        { memberId: 4, name: '人事丙', store: '丙店' },
      ],
      version: '2',
    });
    await session.save(companyKey);
    expect(session.issue).toBe('conflict');
    expect(session.version).toBe('2');
    expect(session.memberIds).toEqual([2, 4]);
    expect(session.reason).toBe('调整分工');
    expect(session.requestKey).not.toBe(requestKey);
    expect(service.SetStewards).toHaveBeenCalledTimes(1);
  });
});
