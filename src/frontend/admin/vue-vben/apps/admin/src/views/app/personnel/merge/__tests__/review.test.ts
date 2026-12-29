// 图 38、39 开单后按原修订核对，以服务端预览凭据提交。
import { expect, it, vi } from 'vitest';

import { proof } from '../pair';
import { inspect, review, selection, workPeriod } from '../review';

// 草稿批次的编号始终是文本。
const receipt = {
  caseId: '007',
  revisionId: '0008',
  version: '90071992547409933',
  revisionNo: '01',
  generation: 2,
};
const pair = {
  kind: 'MERGE',
  basis: 'frozen',
  fromUse: 'SEALED',
  toUse: 'NEVER',
};
const side = { ...proof(), verified: true, history: true, register: true };
const context = { receipt, pair, identity: {} };
const choice = {
  selected: 'RECORD_ONLY',
  from: side,
  to: side,
  documentKind: 'PASSPORT',
  temporaryNumber: '000001',
};

// 无可用原件时不尝试解封，封闭的历史原号不出现在选择项。
it('按本次修订复核，有可用原号才读展示回执', async () => {
  const inspectPair = vi
    .fn()
    .mockResolvedValueOnce(pair)
    .mockResolvedValueOnce({ ...pair, fromUse: 'AVAILABLE' });
  const view = vi
    .fn()
    .mockResolvedValue({ fromIdentity: '0002', fromReceipt: 'seen' });
  const api = {
    InspectPersonnelRecordPair: inspectPair,
    ReadPersonnelRecordIdentity: view,
  };
  const empty = await inspect(api, receipt);
  expect(view).not.toHaveBeenCalled();
  expect(selection(empty)).toEqual(['RECORD_ONLY']);
  const current = await inspect(api, receipt);
  expect(view).toHaveBeenCalledWith({ caseId: '007', revisionId: '0008' });
  expect(selection(current)).toEqual(['FROM', 'RECORD_ONLY']);
});

// 有效期右边界不含当天，按企业日期做日历减法。
it('在职时间显示最后工作日，正确跨闰日', () => {
  expect(
    workPeriod({ validFrom: '2024-01-01', validUntil: '2024-03-01' }, '至今'),
  ).toBe('2024-01-01 – 2024-02-29');
  expect(workPeriod({ validFrom: '2024-01-01' }, '至今')).toBe(
    '2024-01-01 至今',
  );
});

// 业务修订必须按文本保留。
const expectedAction = {
  action: 'SUBMIT',
  caseId: '007',
  revisionNo: '01',
  expectedVersion: receipt.version,
  generation: 2,
  proof: 'fresh',
  requestId: 'original',
};

// 无证明不写，提交必须沿用同一版，不能把输入、原号或审批回执带进无关字段。
it('无请求号先预览，拿到证明后才由经办送审', async () => {
  const call = vi
    .fn()
    .mockResolvedValueOnce({ proof: 'fresh' })
    .mockResolvedValueOnce({ state: 'PENDING' });
  const input = { ...choice };
  await expect(review(call, context, input, 'original')).resolves.toMatchObject(
    { state: 'PENDING' },
  );
  const [preview, submit] = call.mock.calls;
  if (!preview || !submit) throw new Error('缺少预览或送审');
  expect(preview[0].action.requestId).toBeUndefined();
  expect(submit[0].action).toMatchObject(expectedAction);
  expect(submit[0].basis).toBe(pair.basis);
  expect(input.temporaryNumber).toBe('');
  expect(JSON.stringify(call.mock.calls)).not.toContain('000001');
});

// 预览不成时不能提交。
it('没有审批凭据就停止并清空临时证件', async () => {
  const call = vi.fn().mockResolvedValueOnce({});
  const input = { ...choice };
  await expect(review(call, context, input, 'once')).rejects.toMatchObject({
    code: 409,
  });
  expect(call).toHaveBeenCalledTimes(1);
  expect(input.temporaryNumber).toBe('');
});

// 预览失败尚未写入，允许回到核实表单。实际送审无回执时只许查询。
it('预览中断不会被误判成已经送审', async () => {
  const call = vi.fn().mockRejectedValueOnce({ code: 503 });
  await expect(
    review(call, context, { ...choice }, 'once'),
  ).rejects.toMatchObject({ code: 503, preview: true });
  expect(call).toHaveBeenCalledTimes(1);
});

// 带省略字段的原始核对清单。
const items = [
  { category: 'BINDING', reference: '07', original: 'A', recipient: 'B' },
  {
    category: 'SEGMENT',
    reference: '01',
    original: 'A',
    recipient: 'B',
    staffNumber: '0001',
    name: '合成姓名',
    validFrom: '2025-02-04',
  },
];

// 服务端对整份清单核对，预览及提交均不得补写省略的字段。
it('预览及送审原样回传核对清单和原始顺序', async () => {
  const snapshot = structuredClone(items);
  const result = { ...pair, items };
  const api = {
    InspectPersonnelRecordPair: vi.fn().mockResolvedValue(result),
    ReadPersonnelRecordIdentity: vi.fn(),
  };
  const loaded = await inspect(api, receipt);
  const call = vi
    .fn()
    .mockResolvedValueOnce({ proof: 'approved' })
    .mockResolvedValueOnce({ state: 'PENDING' });
  await review(call, loaded, { ...choice }, 'request');
  expect(call).toHaveBeenCalledTimes(2);
  for (const [body] of call.mock.calls) {
    expect(body.items).toBe(items);
    expect(body.items).toStrictEqual(snapshot);
  }
});

// 两类办理都使用完整的审批动作类型，实际预览和确认不得传只读标志。
it.each(['MERGE', 'SPLIT'])('%s 核实和提交均省略只读标志', async (kind) => {
  const data = { ...context, pair: { ...pair, kind } };
  const selected = kind === 'MERGE' ? 'RECORD_ONLY' : '';
  const call = vi
    .fn()
    .mockResolvedValueOnce({ proof: 'fresh' })
    .mockResolvedValueOnce({ state: 'PENDING' });
  await review(call, data, { ...choice, selected }, 'once');
  expect(call).toHaveBeenCalledTimes(2);
  for (const [input] of call.mock.calls) {
    expect(input.action).toHaveProperty('resultOnly', undefined);
    expect(JSON.stringify(input.action)).not.toContain('resultOnly');
  }
});
