// 核验仅在本次打开的单据和原件版本上受理。
import { beforeEach, expect, it, vi } from 'vitest';
import { useVerification } from '../workflow';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
const verify = vi.hoisted(() => ({
  ReadEntryVerification: vi.fn(),
  ViewEntryMaterial: vi.fn(),
  AckEntryMaterialView: vi.fn(),
  VerifyEntryItem: vi.fn(),
  ResolveEntryDispute: vi.fn(),
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-command')),
  ...(await import('../../../../../api/composables/personnel')),
  usePersonnel: () => ({ verify }),
}));

const target = {
  caseId: '9007199254740998',
  version: '003',
  revisionId: '42',
  fillEpoch: '09',
};
const photo = {
  assetId: '0005',
  edition: '07',
  category: 'ID_FRONT',
  sequence: 1,
};
const item = {
  item: 'name',
  state: 'PENDING',
  recognitionHint: 'MATCH',
  generation: 3,
};
const view = {
  target,
  stage: 'VERIFY',
  originals: [photo],
  items: [item],
  values: { name: '虚构甲' },
};

beforeEach(() => {
  vi.resetAllMocks();
  verify.ReadEntryVerification.mockResolvedValue(view);
  verify.ViewEntryMaterial.mockResolvedValue({
    content: 'AQID',
    readKey: '虚构回执',
  });
  verify.AckEntryMaterialView.mockResolvedValue({});
});

// 打开并确认本次原件实际展示。
async function open() {
  const flow = useVerification();
  await flow.load(target.caseId);
  const source = flow.photos.value[0];
  if (!source) throw new Error('缺少原件');
  await source.read();
  await source.shown('虚构回执');
  flow.draft.value.name = { choice: 'pass' };
  return flow;
}

it('核验用途只取原单，不用重新录入的编号，回执成功才发起核验', async () => {
  const flow = await open();
  expect(verify.ReadEntryVerification).toHaveBeenCalledWith({
    caseId: target.caseId,
    purpose: 'VERIFY',
  });
  expect(verify.AckEntryMaterialView).toHaveBeenCalledWith({
    caseId: target.caseId,
    assetId: '0005',
    edition: '07',
    readKey: '虚构回执',
  });
  const next = { ...target, version: '004' };
  verify.VerifyEntryItem.mockResolvedValue({ target: next, stage: 'VERIFY' });
  verify.ReadEntryVerification.mockResolvedValue({
    ...view,
    target: next,
    items: [{ ...item, state: 'PASSED' }],
  });
  await flow.save();
  expect(verify.VerifyEntryItem).toHaveBeenCalledWith(
    expect.objectContaining({
      target,
      item: 'name',
      readKey: '虚构回执',
      generation: 3,
      pass: true,
    }),
  );
  expect(flow.seen.value.ID_FRONT).toBeFalsy();
  expect(flow.draft.value.name).toBeUndefined();
});

it('拒绝展示时不能通过，迟到的回执不能带到另一单', async () => {
  const flow = useVerification();
  await flow.load(target.caseId);
  const source = flow.photos.value[0];
  if (!source) throw new Error('缺少原件');
  verify.AckEntryMaterialView.mockRejectedValueOnce({ code: 403 });
  await expect(source.shown('未展示')).rejects.toBeDefined();
  expect(flow.seen.value.ID_FRONT).toBeFalsy();
  flow.clear();
  await expect(source.shown('旧回执')).rejects.toBeDefined();
  expect(flow.view.value).toBeUndefined();
  expect(verify.AckEntryMaterialView).toHaveBeenCalledTimes(1);
});

it('同一项已知失败后重试沿用原号，输入保留', async () => {
  const flow = await open();
  verify.VerifyEntryItem.mockRejectedValue({ code: 400 });
  await flow.save();
  await flow.save();
  expect(verify.VerifyEntryItem).toHaveBeenCalledTimes(2);
  const calls = verify.VerifyEntryItem.mock.calls;
  expect(calls[0]?.[0].requestId).toBeTruthy();
  expect(calls[1]?.[0].requestId).toBe(calls[0]?.[0].requestId);
  expect(flow.draft.value.name?.choice).toBe('pass');
});

it('结果未知先回查，原版本不重办，最新内容有变化要求重新核对', async () => {
  const flow = await open();
  verify.VerifyEntryItem.mockRejectedValue({ code: 503 });
  await flow.save();
  await flow.save();
  await flow.lookup();
  expect(flow.pending.value).toBe(true);
  verify.ReadEntryVerification.mockResolvedValue({
    ...view,
    target: { ...target, version: '04' },
    values: { name: '最新甲' },
  });
  await flow.lookup();
  expect(flow.conflict.value).toBe(true);
  expect(flow.view.value?.values?.name).toBe('最新甲');
  expect(verify.VerifyEntryItem).toHaveBeenCalledOnce();
});

it('另一位 HR 已经保存，回读后重新核对，禁止自动覆盖', async () => {
  const flow = await open();
  verify.VerifyEntryItem.mockRejectedValue({ code: 409 });
  verify.ReadEntryVerification.mockResolvedValue({
    ...view,
    target: { ...target, version: '09' },
    items: [{ ...item, generation: 4 }],
  });
  await flow.save();
  expect(flow.conflict.value).toBe(true);
  expect(flow.view.value?.target?.version).toBe('09');
  expect(flow.draft.value.name?.choice).toBeUndefined();
  await flow.save();
  expect(verify.VerifyEntryItem).toHaveBeenCalledOnce();
});

it('核实异议带上当前目标和非空说明，不提交空原因', async () => {
  const flow = await open();
  await expect(flow.resolve(true, '  ')).rejects.toBeDefined();
  verify.ResolveEntryDispute.mockResolvedValue({ target, stage: 'VERIFY' });
  await flow.resolve(false, '  已核对原件  ');
  expect(verify.ResolveEntryDispute).toHaveBeenCalledOnce();
  expect(verify.ResolveEntryDispute).toHaveBeenCalledWith(
    expect.objectContaining({ target, reason: '已核对原件', wrong: false }),
  );
});
