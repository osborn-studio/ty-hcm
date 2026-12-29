// 审批预览与受理只使用同一原单和批准的操作。
import { beforeEach, expect, it, vi } from 'vitest';

import { useEntryApproval } from '../approval';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
const api = vi.hoisted(() => ({
  approval: {
    PreviewPersonnelApproval: vi.fn(),
    ChangePersonnelApproval: vi.fn(),
  },
  verify: { ReadEntryVerification: vi.fn() },
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-command')),
  ...(await import('../../../../../api/composables/personnel')),
  usePersonnel: () => api,
}));

const target = {
  caseId: '9007199254740999',
  revisionNo: '07',
  expectedVersion: '19',
  generation: 3,
};
const preview = {
  caseId: target.caseId,
  revisionNo: '07',
  version: '19',
  generation: 3,
  proof: '虚构预览',
};

beforeEach(() => {
  vi.resetAllMocks();
  api.approval.PreviewPersonnelApproval.mockResolvedValue(preview);
  api.approval.ChangePersonnelApproval.mockResolvedValue({
    ...preview,
    version: '20',
    state: 'PENDING',
  });
});

it.each(['SUBMIT', 'WITHDRAW'] as const)(
  '%s 单据预览后需再次确认，重试沿用同一请求号',
  async (action) => {
    const flow = useEntryApproval();
    await flow.prepare({ ...target, action });
    expect(api.approval.PreviewPersonnelApproval).toHaveBeenCalledWith({
      ...target,
      action,
    });
    expect(api.approval.ChangePersonnelApproval).not.toHaveBeenCalled();
    api.approval.ChangePersonnelApproval.mockRejectedValueOnce({ code: 400 });
    await flow.confirm();
    await flow.confirm();
    const calls = api.approval.ChangePersonnelApproval.mock.calls;
    expect(calls).toHaveLength(2);
    expect(calls[0]?.[0]).toMatchObject({
      ...target,
      action,
      proof: preview.proof,
    });
    expect(calls[1]?.[0].requestId).toBe(calls[0]?.[0].requestId);
    expect(flow.result.value?.version).toBe('20');
  },
);

it('不预览不受理，错版预览和旧单据响应不可挪用', async () => {
  const flow = useEntryApproval();
  await flow.confirm();
  api.approval.PreviewPersonnelApproval.mockResolvedValueOnce({
    ...preview,
    caseId: '1',
  });
  await flow.prepare({ ...target, action: 'SUBMIT' });
  await flow.confirm();
  const request = flow.prepare({ ...target, action: 'WITHDRAW' });
  flow.clear();
  await request;
  await flow.confirm();
  expect(api.approval.ChangePersonnelApproval).not.toHaveBeenCalled();
});

it('审批结果未知仅查询当前详情，不用原预览重办', async () => {
  const flow = useEntryApproval();
  const input = { ...target, action: 'SUBMIT' as const };
  await flow.prepare(input);
  api.approval.ChangePersonnelApproval.mockRejectedValueOnce({ code: 503 });
  await flow.confirm();
  await flow.confirm();
  await flow.prepare(input);
  expect(flow.pending.value).toBe(true);
  api.verify.ReadEntryVerification.mockResolvedValue({
    target: { caseId: target.caseId },
    stage: 'APPROVING',
  });
  expect(await flow.lookup()).toBe('APPROVING');
  expect(api.verify.ReadEntryVerification).toHaveBeenCalledWith({
    caseId: target.caseId,
    purpose: 'DETAIL',
  });
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledOnce();
  expect(api.approval.PreviewPersonnelApproval).toHaveBeenCalledOnce();
});

it('冲突清除预览，不自动带新版本重试', async () => {
  const flow = useEntryApproval();
  await flow.prepare({ ...target, action: 'SUBMIT' });
  api.approval.ChangePersonnelApproval.mockRejectedValueOnce({ code: 409 });
  await flow.confirm();
  await flow.confirm();
  expect(flow.conflict.value).toBe(true);
  expect(flow.preview.value).toBeUndefined();
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledOnce();
});
it('预览核对原修订标识，命令正文不扩展协议字段', async () => {
  const flow = useEntryApproval();
  api.approval.PreviewPersonnelApproval.mockResolvedValueOnce({
    ...preview,
    revisionId: '旧修订',
  });
  await flow.prepare({ ...target, action: 'SUBMIT' }, '本次修订');
  expect(flow.conflict.value).toBe(true);
  expect(flow.preview.value).toBeUndefined();
  expect(
    api.approval.PreviewPersonnelApproval.mock.lastCall?.[0],
  ).not.toHaveProperty('revisionId');
});
it('未知的旧单不会阻止新单独立办理', async () => {
  const flow = useEntryApproval();
  await flow.prepare({ ...target, action: 'SUBMIT' });
  api.approval.ChangePersonnelApproval.mockRejectedValueOnce({ code: 503 });
  await flow.confirm();
  flow.clear();
  api.approval.PreviewPersonnelApproval.mockResolvedValueOnce({
    ...preview,
    caseId: '02',
  });
  await flow.prepare({ ...target, caseId: '02', action: 'SUBMIT' });
  await flow.confirm();
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledTimes(2);
});
