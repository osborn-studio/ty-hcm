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
// 每一份通行凭据只认本次核验依据，换版后必须真实重看。
it('两项通过逐个保存，后一项等待新版照片真正展示', async () => {
  const items = [item, { ...item, item: 'identity.number' }];
  verify.ReadEntryVerification.mockResolvedValue({ ...view, items });
  const flow = await open();
  flow.draft.value['identity.number'] = { choice: 'pass' };
  const next = { ...target, version: '04' };
  const last = { ...target, version: '05' };
  verify.VerifyEntryItem.mockResolvedValueOnce({
    target: next,
  }).mockResolvedValueOnce({ target: last });
  verify.ReadEntryVerification.mockResolvedValueOnce({
    ...view,
    target: next,
    items: [{ ...item, state: 'PASSED' }, items[1]],
  }).mockResolvedValueOnce({
    ...view,
    target: last,
    items: items.map((row) => ({ ...row, state: 'PASSED' })),
  });
  const saved = flow.save();
  await vi.waitFor(() => expect(flow.view.value?.target?.version).toBe('04'));
  expect(verify.VerifyEntryItem).toHaveBeenCalledOnce();
  await flow.photos.value[0]?.shown('新版展示');
  expect(await saved).toBe(true);
  expect(verify.VerifyEntryItem.mock.lastCall?.[0]).toMatchObject({
    target: next,
    item: 'identity.number',
    readKey: '新版展示',
  });
  expect(flow.view.value?.target?.version).toBe('05');
});

it('退回需单独确认，整批一次提交，不把退回当保存', async () => {
  const allowed = { ...item, canReturn: true };
  const items = [allowed, { ...allowed, item: 'identity.number' }];
  verify.ReadEntryVerification.mockResolvedValue({ ...view, items });
  const flow = await open();
  flow.draft.value.name = { choice: 'return', note: '请核对姓名' };
  flow.draft.value['identity.number'] = {
    choice: 'return',
    note: '请核对号码',
  };
  verify.VerifyEntryItem.mockResolvedValue({ target, stage: 'SUPPLEMENT' });
  await flow.save();
  expect(verify.VerifyEntryItem).not.toHaveBeenCalled();
  await flow.sendBack();
  expect(verify.VerifyEntryItem).toHaveBeenCalledOnce();
  expect(verify.VerifyEntryItem.mock.lastCall?.[0]).toMatchObject({
    target,
    returns: [
      {
        item: 'name',
        generation: 3,
        readKey: '虚构回执',
        explanation: '请核对姓名',
        otherOwner: false,
      },
      {
        item: 'identity.number',
        generation: 3,
        readKey: '虚构回执',
        explanation: '请核对号码',
        otherOwner: false,
      },
    ],
  });
  expect(flow.view.value).toBeUndefined();
});

it('重新识别复用当前项和代次，不代替核验结论', async () => {
  const flow = await open();
  verify.VerifyEntryItem.mockResolvedValue({ target, stage: 'VERIFY' });
  await flow.retry(item);
  const body = verify.VerifyEntryItem.mock.lastCall?.[0];
  expect(body).toMatchObject({
    target,
    item: 'name',
    generation: 3,
    retryRecognition: true,
  });
  expect(body).not.toHaveProperty('pass');
});
it('整批退回结果未知时从详情确认已转补交，不能再写入', async () => {
  verify.ReadEntryVerification.mockResolvedValueOnce({
    ...view,
    items: [{ ...item, canReturn: true }],
  });
  const flow = await open();
  flow.draft.value.name = { choice: 'return', note: '请本人重填' };
  verify.VerifyEntryItem.mockRejectedValue({ code: 503 });
  await flow.sendBack();
  verify.ReadEntryVerification.mockResolvedValueOnce({
    target: { ...target, version: '04' },
    stage: 'SUPPLEMENT',
  });
  await flow.lookup();
  expect(verify.ReadEntryVerification.mock.lastCall?.[0]).toMatchObject({
    purpose: 'DETAIL',
  });
  expect(flow.view.value?.stage).toBe('SUPPLEMENT');
  expect(flow.pending.value).toBe(false);
  expect(flow.conflict.value).toBe(false);
  expect(verify.VerifyEntryItem).toHaveBeenCalledOnce();
});

// 原审核人撤回后，只有手机号带回本次可退回的资格。
async function reopenedPhone() {
  const passed = { ...item, state: 'PASSED' };
  const phone = { ...passed, item: 'phone', canReturn: true };
  verify.ReadEntryVerification.mockResolvedValue({
    ...view,
    items: [passed, phone],
    actions: ['RETURN_FIELDS'],
  });
  const flow = useVerification();
  await flow.load(target.caseId);
  return flow;
}

it('撤回后只退回获准的已通过手机，不覆盖无关结论', async () => {
  const flow = await reopenedPhone();
  expect(Object.keys(flow.draft.value)).toEqual(['phone']);
  expect(flow.summary.value.submit).toBe(true);
  flow.draft.value.phone = { choice: 'return', note: '请核对电话' };
  expect(flow.summary.value.submit).toBe(false);
  expect(flow.summary.value.returns).toBe(1);
  verify.VerifyEntryItem.mockResolvedValue({ target, stage: 'SUPPLEMENT' });
  await flow.sendBack();
  expect(verify.VerifyEntryItem.mock.lastCall?.[0]).toMatchObject({
    target,
    returns: [{ item: 'phone', generation: 3, explanation: '请核对电话' }],
  });
});

it('退回冲突后如已失去该项退回资格，清除选择和原因', async () => {
  const flow = await reopenedPhone();
  flow.draft.value.phone = { choice: 'return', note: '请核对电话' };
  verify.VerifyEntryItem.mockRejectedValue({ code: 409 });
  verify.ReadEntryVerification.mockResolvedValue({
    ...view,
    target: { ...target, version: '004' },
    items: [{ ...item, item: 'phone', state: 'PASSED' }],
  });
  await flow.sendBack();
  expect(flow.conflict.value).toBe(true);
  expect(flow.summary.value.returns).toBe(0);
  expect(flow.draft.value).not.toHaveProperty('phone');
  expect(verify.VerifyEntryItem).toHaveBeenCalledOnce();
});

// 姓名保存后，第二项必须使用下一版依据。
function afterName(row: typeof view, nextItem: typeof item) {
  const next = { ...target, version: '04' };
  const items = [{ ...item, state: 'PASSED' }, nextItem];
  verify.VerifyEntryItem.mockResolvedValueOnce({ target: next });
  verify.ReadEntryVerification.mockResolvedValueOnce({
    ...row,
    items,
    target: next,
  });
  return next;
}

// 姓名和手机连续保存时，中间版尚未展示就会被下一笔写入换掉。
it('下一项是仅需说明的手机时，不发起中间版原件请求', async () => {
  const phone = { ...item, item: 'phone' };
  const items = [item, phone];
  verify.ReadEntryVerification.mockResolvedValue({ ...view, items });
  const flow = await open();
  flow.draft.value.phone = { choice: 'pass', note: '已当面确认' };
  afterName(view, phone);
  let requested = -1;
  verify.VerifyEntryItem.mockImplementationOnce(() => {
    requested = flow.photos.value.length;
    return Promise.resolve({ target });
  });
  expect(await flow.save()).toBe(true);
  expect(requested).toBe(0);
  expect(flow.photos.value).toHaveLength(1);
});

// 核验姓名后只看新版本银行卡，不能让无关的证件回执与卡号保存竞争。
it('保存中间版本只为下一项读取关联原件', async () => {
  const bank = { ...item, item: 'bank.number' };
  const originals = [photo, { ...photo, assetId: '06', category: 'BANK_CARD' }];
  const row = { ...view, originals, items: [item, bank] };
  verify.ReadEntryVerification.mockResolvedValue(row);
  const flow = await open();
  await flow.photos.value[1]?.shown('首次卡片');
  flow.draft.value['bank.number'] = { choice: 'pass' };
  const next = afterName(row, bank);
  verify.VerifyEntryItem.mockResolvedValueOnce({ target });
  const saved = flow.save();
  await vi.waitFor(() => expect(flow.view.value?.target).toEqual(next));
  const photos = flow.photos.value;
  await photos.find((file) => file.key === 'BANK_CARD')?.shown('新版卡片');
  expect(await saved).toBe(true);
  expect(photos.map((file) => file.key)).toEqual(['BANK_CARD']);
  expect(flow.photos.value).toHaveLength(2);
});
