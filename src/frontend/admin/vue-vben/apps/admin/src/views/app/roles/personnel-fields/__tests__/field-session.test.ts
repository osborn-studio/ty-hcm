// 资料设置会话覆盖预览凭证、在办阻断、并发重读和失败留稿。
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { FieldSession } from '../field-session';

// 虚构职责和单元格，不涉及员工正文。
const current = {
  companyVersion: '0007',
  storeVersion: '0011',
  data: [{ duty: 'operator', cells: { name: 'read' } }],
  differences: [],
  mode: 'INDEPENDENT',
  proof: 'proof-before',
};
const scope = { companyKey: 'company', orgId: 8 };
// 使用实际错误分类与提示，词条保留键供用例逐项断言。
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel')),
  ...(await import('../../../../../api/composables/personnel-command')),
}));

const service = vi.hoisted(() => ({
  ReadFieldMatrix: vi.fn(),
  PreviewFieldMatrix: vi.fn(),
  SaveFieldMatrix: vi.fn(),
  FieldHistory: vi.fn(),
  FieldNotices: vi.fn(),
  ReadStewards: vi.fn(),
  SetStewards: vi.fn(),
}));

// 每个用例从同一服务端版本开始编辑。
async function fixture() {
  service.ReadFieldMatrix.mockResolvedValue(current);
  const session = new FieldSession(service as never);
  await session.read(scope);
  session.draft = [{ duty: 'operator', cells: { name: 'write' } }];
  session.mode = 'INDEPENDENT';
  session.reason = '门店核对需要';
  return session;
}

describe('资料设置预览和保存', () => {
  beforeEach(() => vi.resetAllMocks());

  it.each([
    [400, 'personnel.error400'],
    [403, 'personnel.denied'],
    [503, 'personnel.unknown'],
    [undefined, 'personnel.unknown'],
  ] as const)('保存失败 %s 按实际原因提示并保留草稿', async (code, key) => {
    const session = await fixture();
    service.PreviewFieldMatrix.mockResolvedValue({ ...current, proof: 'next' });
    service.SaveFieldMatrix.mockRejectedValue({ code });
    await session.preview(scope);
    await session.save(scope);
    expect(session.draft[0]?.cells?.name).toBe('write');
    expect(session.issue).toBe(
      key === 'personnel.unknown' ? 'unknown' : 'rejected',
    );
    expect(session.saveMessage).toBe(key);
  });

  it('预览只传草稿和版本，保存用原请求号、原因和预览凭证', async () => {
    const session = await fixture();
    service.PreviewFieldMatrix.mockResolvedValue({ ...current, proof: 'next' });
    service.SaveFieldMatrix.mockResolvedValue({ ...current, proof: 'saved' });
    await session.preview(scope);
    const preview = service.PreviewFieldMatrix.mock.calls[0]?.[0];
    const requestKey = session.requestKey;
    expect(requestKey).toBeTruthy();
    for (const key of ['requestKey', 'reason', 'proof']) {
      expect(preview).not.toHaveProperty(key);
    }
    expect(preview).toMatchObject({
      scope,
      mode: 'INDEPENDENT',
      companyVersion: '0007',
      storeVersion: '0011',
      updateMask: 'data,mode',
      data: session.draft,
    });
    await session.save(scope);
    expect(service.SaveFieldMatrix).toHaveBeenCalledWith({
      ...preview,
      proof: 'next',
      reason: '门店核对需要',
      requestKey,
    });
    const saved = service.SaveFieldMatrix.mock.calls[0]?.[0];
    expect(saved).not.toHaveProperty('permissions');
    expect(JSON.stringify(saved)).not.toContain('catalogOnly');
  });

  it('在办单据受影响时显示张数且禁止保存', async () => {
    const session = await fixture();
    service.PreviewFieldMatrix.mockResolvedValue({
      ...current,
      blocked: 3,
      inProgress: 3,
      mandatoryViolation: true,
    });
    await session.preview(scope);
    expect(session.blockedCount).toBe(3);
    expect(session.issue).toBe('blocked');
    await session.save(scope);
    expect(service.SaveFieldMatrix).not.toHaveBeenCalled();
    expect(session.reason).toBe('门店核对需要');
  });

  it('后保存者看到最新设置并保留草稿重新确认', async () => {
    const session = await fixture();
    service.PreviewFieldMatrix.mockResolvedValue({ ...current, proof: 'next' });
    service.SaveFieldMatrix.mockRejectedValue({ code: 409 });
    service.ReadFieldMatrix.mockResolvedValue({
      ...current,
      companyVersion: '0008',
      data: [{ duty: 'operator', cells: { name: 'none' } }],
    });
    await session.preview(scope);
    const firstKey = session.requestKey;
    await session.save(scope);
    expect(service.ReadFieldMatrix).toHaveBeenCalledWith(scope);
    expect(session.issue).toBe('conflict');
    expect(session.source?.companyVersion).toBe('0008');
    expect(session.draft[0]?.cells?.name).toBe('write');
    expect(session.reason).toBe('门店核对需要');
    expect(session.requestKey).not.toBe(firstKey);
    expect(session.previewData).toBeUndefined();
  });

  it('保存结果未知只提供回查，不换号重发也不丢草稿', async () => {
    const session = await fixture();
    service.PreviewFieldMatrix.mockResolvedValue({ ...current, proof: 'next' });
    service.SaveFieldMatrix.mockRejectedValue({ code: 503 });
    await session.preview(scope);
    const firstKey = session.requestKey;
    await session.save(scope);
    expect(session.issue).toBe('unknown');
    expect(session.requestKey).toBe(firstKey);
    expect(session.draft[0]?.cells?.name).toBe('write');
    expect(session.reason).toBe('门店核对需要');
    expect(service.SaveFieldMatrix).toHaveBeenCalledTimes(1);
  });

  it('负责人资格失效后清空旧矩阵，不保留可见内容', async () => {
    const session = await fixture();
    service.ReadFieldMatrix.mockRejectedValue({ code: 403 });
    await session.read(scope);
    expect(session.issue).toBe('readFailed');
    expect(session.source).toBeUndefined();
    expect(session.draft).toEqual([]);
    expect(session.previewData).toBeUndefined();
  });

  it('快速切换公司时丢弃旧范围的迟到矩阵', async () => {
    const session = new FieldSession(service as never);
    let acceptFirst: ((value: typeof current) => void) | undefined;
    let acceptSecond: ((value: typeof current) => void) | undefined;
    service.ReadFieldMatrix.mockImplementationOnce(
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
    const first = session.read({ companyKey: 'first' });
    const second = session.read({ companyKey: 'second' });
    acceptSecond?.({ ...current, companyVersion: 'second' });
    await second;
    acceptFirst?.({ ...current, companyVersion: 'first' });
    await first;
    expect(session.source?.companyVersion).toBe('second');
  });
});
