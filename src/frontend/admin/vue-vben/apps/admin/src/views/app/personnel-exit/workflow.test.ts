// 图46保存草稿与图47确认送审。
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { approvalFlow, draftWorkflow, queryOnly, voidOnce } from './workflow';

// 使用实际的请求号和回查状态机，只固定生成的标识。
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => import('../../../api/composables/personnel-command'));
beforeEach(() => {
  vi.stubGlobal('crypto', { randomUUID: () => '同一次' });
});
afterEach(() => {
  vi.unstubAllGlobals();
});

// 只使用合成员工及回执。
const input = {
  employmentNo: '0002',
  expectedVersion: '23',
  objectId: '门店',
  lastDay: '2026-12-03',
  reason: 'OTHER',
  explanation: '合成说明',
  handovers: [],
};
const row = {
  caseId: '111',
  revisionNo: '2',
  revisionId: '222',
  version: '9007199254740993',
};
// 区分建稿、修订、预览和提交四个动作。
function calls() {
  return {
    read: vi.fn().mockResolvedValue({ result: row }),
    issue: vi.fn().mockResolvedValue(row),
    save: vi.fn().mockResolvedValue({ ...row, version: '9007199254740994' }),
    preview: vi.fn().mockResolvedValue({ proof: '本次预览' }),
    submit: vi.fn().mockResolvedValue({ state: 'PENDING' }),
  };
}

// 要求每一次预览只携保存后的原定位。
const expectedPreview = {
  caseId: '111',
  revisionNo: '2',
  expectedVersion: row.version,
  action: 'SUBMIT',
};

// 手动保存后再送审，不再创建或修改相同草稿。
it('原稿不变时复用定位，按保存回执预览后送审', async () => {
  const api = calls();
  const flow = draftWorkflow(api);
  await flow.save(input);
  expect(api.submit).not.toHaveBeenCalled();
  await flow.save(input);
  await flow.submit();
  expect(api.issue).toHaveBeenCalledTimes(1);
  expect(api.save).not.toHaveBeenCalled();
  expect(api.preview).toHaveBeenCalledWith(expectedPreview);
  expect(api.submit).toHaveBeenCalledWith({
    ...api.preview.mock.calls[0]?.[0],
    proof: '本次预览',
    requestId: '同一次',
  });
});

// 修订号、工作和工作版本不可混用。
it('继续填写只提交原修订定位，内层带请求号', async () => {
  const api = calls();
  const flow = draftWorkflow(api, row);
  await flow.save(input);
  expect(api.save).toHaveBeenCalledWith({
    caseId: '111',
    revisionNo: '2',
    revisionId: '222',
    expectedVersion: row.version,
    exit: { ...input, requestId: '同一次' },
  });
  expect(api.issue).not.toHaveBeenCalled();
  await flow.submit();
  expect(api.preview.mock.calls[0]?.[0].expectedVersion).toBe(
    '9007199254740994',
  );
});

// 丢失预览凭据不能提交。
it('没有有效预览时不写入，保留已存稿', async () => {
  const api = calls();
  api.preview.mockResolvedValue({});
  const flow = draftWorkflow(api);
  await flow.save(input);
  await expect(flow.submit()).rejects.toMatchObject({ code: 409 });
  expect(api.submit).not.toHaveBeenCalled();
  expect(flow.current()).toMatchObject(row);
});

// 原单送审成功后的只读回执。
const receipt = {
  caseId: row.caseId,
  resultAction: 'SUBMIT',
  state: 'PENDING',
};

// 结果未知只读回执，不重新签发凭据或发送确认。
it('提交超时重查原回执，已保存的内容不重办', async () => {
  const api = calls();
  api.submit.mockRejectedValueOnce({ code: 503 });
  const flow = draftWorkflow(api);
  await flow.save(input);
  await expect(flow.submit()).rejects.toMatchObject({ code: 503 });
  api.preview.mockResolvedValueOnce(receipt);
  expect(await flow.lookup()).toEqual(receipt);
  expect(api.preview.mock.calls).toEqual([
    [expectedPreview],
    [resultQuery('SUBMIT')],
  ]);
  expect(api.issue).toHaveBeenCalledTimes(1);
  expect(api.submit).toHaveBeenCalledTimes(1);
  expect(api.submit.mock.calls[0]?.[0].requestId).toBe('同一次');
});

// 只查询原单原动作，不能携带预览凭据、代次或修订内容。
function resultQuery(action: string) {
  return { caseId: row.caseId, action, resultOnly: true, requestId: '同一次' };
}

// 不将错单或错动作的回执判作本次成功。
it('撤回超时，回执动作和单据均吻合才能结束核对', async () => {
  const api = calls();
  api.submit.mockRejectedValueOnce({ code: 503 });
  const flow = approvalFlow(api);
  await expect(
    flow.approve({ ...expectedPreview, action: 'WITHDRAW' }),
  ).rejects.toMatchObject({ code: 503 });
  const reply = { caseId: row.caseId, resultAction: 'WITHDRAW' };
  api.preview
    .mockResolvedValueOnce({ ...reply, caseId: '999' })
    .mockResolvedValueOnce({ ...reply, resultAction: 'SUBMIT' })
    .mockResolvedValueOnce(reply);
  await expect(flow.lookup()).rejects.toMatchObject({ code: 503 });
  await expect(flow.lookup()).rejects.toMatchObject({ code: 503 });
  expect(await flow.lookup()).toEqual(reply);
  expect(api.submit).toHaveBeenCalledTimes(1);
  expect(api.preview).toHaveBeenLastCalledWith(resultQuery('WITHDRAW'));
});

// 首次创建不含原单定位，查不到明确回执就继续只读。
it('建稿超时只以原请求号和工作查回执，空回执不得继续送审', async () => {
  const api = calls();
  api.issue.mockRejectedValueOnce({ code: 503 });
  api.read.mockResolvedValueOnce({});
  const flow = draftWorkflow(api);
  await expect(flow.save(input)).rejects.toMatchObject({ code: 503 });
  await expect(flow.lookup()).rejects.toMatchObject({ code: 503 });
  await flow.lookup();
  const query = {
    resultAction: 'CREATE',
    employmentNo: '0002',
    requestId: '同一次',
  };
  expect(api.read.mock.calls).toEqual([[query], [query]]);
  expect(api.issue).toHaveBeenCalledTimes(1);
  expect(api.submit).not.toHaveBeenCalled();
  expect(flow.current()).toMatchObject(row);
});

// 查询不得向读取入口转发版本或草稿内容。
const lookup = {
  caseId: row.caseId,
  revisionId: row.revisionId,
  revisionNo: row.revisionNo,
  requestId: '同一次',
};

it('修订超时只按内层原请求号和修订定位查询', async () => {
  const api = calls();
  api.save.mockRejectedValueOnce({ code: 503 });
  const flow = draftWorkflow(api, row);
  await expect(flow.save(input)).rejects.toMatchObject({ code: 503 });
  await flow.lookup();
  expect(api.save).toHaveBeenCalledTimes(1);
  expect(api.save.mock.calls[0]?.[0].exit.requestId).toBe(lookup.requestId);
  expect(api.read).toHaveBeenCalledWith({ ...lookup, resultAction: 'SAVE' });
});

// 作废回查不能再调用作废，也不能用列表中是否存在来猜结果。
it('作废超时只查询作废受理凭据', async () => {
  const api = calls();
  const write = vi.fn().mockRejectedValueOnce({ code: 503 });
  const remove = voidOnce(write, api.read);
  await expect(remove(row)).rejects.toMatchObject({ code: 503 });
  await remove(row);
  expect(write).toHaveBeenCalledTimes(1);
  expect(write.mock.calls[0]?.[0].requestId).toBe(lookup.requestId);
  expect(api.read).toHaveBeenCalledWith({ ...lookup, resultAction: 'VOID' });
});

// 查询限流不能等同于原写入被拒，否则会用新输入覆盖仍在核对的草稿。
it('原办理结果未明时回查被限流仍只允许查询，首次未受理可以重新提交', () => {
  expect(queryOnly(429, true, true)).toBe(true);
  expect(queryOnly(429, true, false)).toBe(false);
  expect(queryOnly(503, true, false)).toBe(true);
  expect(queryOnly('network', false, false)).toBe(false);
  expect(queryOnly(409, true, true)).toBe(false);
});
