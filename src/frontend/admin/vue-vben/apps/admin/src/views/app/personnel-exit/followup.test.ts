// 图47更新交接、追加更正、改派和人工核对。
import { expect, it, vi } from 'vitest';

import { entries, followupActions, sendFollowup } from './followup';

const item = {
  id: '002',
  version: '9007199254740999',
  edition: '3',
  kind: 'CUSTOM',
  status: 'CLOSED',
  routing: 'MANUAL',
  actions: ['CLOSE', 'CORRECT', 'NOTE'],
};
const values = { proofRef: ' 合成说明 ', requestId: '同一次' };
const task = { caseId: '01', item, action: 'CORRECT' };

// 已保存的完成不能改回，更正指向原事项，回读保留前后两条。
it('更正以原项为依据，禁止将完成项改回', async () => {
  const correct = vi.fn();
  await sendFollowup({ CorrectPersonnelFollowup: correct }, task, values);
  expect(correct).toHaveBeenCalledWith({
    requestId: '同一次',
    caseId: '01',
    followupId: '002',
    expectedVersion: item.version,
    expectedEdition: '3',
    correctionKey: '同一次',
    proofRef: '合成说明',
  });
  expect(followupActions(item)).toEqual(['CORRECT', 'NOTE']);
  const prior = { ...item, superseded: true };
  const next = { ...item, id: '003', priorId: '002', note: '补充核对' };
  expect(entries([prior, next]).map((x) => x.state)).toEqual([
    'CLOSED',
    'CLOSED',
  ]);
  expect(followupActions(prior)).toEqual([]);
});

// 没有可核实结果时不暗示已结清。
it('没有核对结果显示还没核对，人工已受理也不等于完成', () => {
  const rows = entries([
    { kind: 'SETTLEMENT', status: 'PENDING' },
    { kind: 'BALANCE' },
    { kind: 'SCHEDULE', deliveryState: 'ACCEPTED' },
    { kind: 'CUSTOM', status: 'PENDING' },
  ]);
  expect(rows.map((x) => x.state)).toEqual([
    'UNKNOWN',
    'UNKNOWN',
    'ACCEPTED',
    'PENDING',
  ]);
});

// 按本人交接项的版次传递补记、办结。
it('未完成只补记说明，办结使用同一条的版次', async () => {
  const note = vi.fn(),
    close = vi.fn();
  const open = { ...item, status: 'PENDING' };
  await sendFollowup(
    { AddPersonnelFollowupNote: note },
    { ...task, item: open, action: 'NOTE' },
    values,
  );
  await sendFollowup(
    { ClosePersonnelFollowup: close },
    { ...task, item: open, action: 'CLOSE' },
    values,
  );
  expect(note).toHaveBeenCalledWith({
    ...close.mock.calls[0]![0],
    noteKey: '同一次',
  });
  expect(close.mock.calls[0]![0]).toMatchObject({
    followupId: '002',
    expectedEdition: '3',
    proofRef: '合成说明',
  });
});

// 改派只允许获权候选人。
it('改派只传获选成员，未授权或错误候选不发送', async () => {
  const reassign = vi.fn();
  const source = {
    ...item,
    status: 'PENDING',
    actions: ['REASSIGN'],
    candidates: [{ memberId: '04', name: '合成同事' }],
  };
  const call = (ownerMemberId: string) =>
    sendFollowup(
      { ReassignPersonnelFollowup: reassign },
      { ...task, item: source, action: 'REASSIGN' },
      { ...values, ownerMemberId },
    );
  await expect(call('05')).rejects.toMatchObject({ code: 400 });
  await call('04');
  expect(reassign).toHaveBeenCalledTimes(1);
  expect(reassign.mock.calls[0]![0]).toMatchObject({
    ownerMemberId: '04',
    expectedVersion: item.version,
  });
});

// 未查清只登记核对证据，有明确结果才带回执。
it('核对与结果沿用事项版本，不对未知结果猜回执', async () => {
  const check = vi.fn(),
    record = vi.fn();
  const source = {
    ...item,
    actions: ['MANUAL_RESULT', 'MANUAL_CHECK'],
    status: 'PENDING',
    routing: 'DELIVERY',
  };
  const input = { ...task, item: source, action: 'MANUAL_RESULT' };
  await sendFollowup(
    { ManualCheckPersonnelFollowup: check },
    { ...input, action: 'MANUAL_CHECK' },
    values,
  );
  const call = (result: string) =>
    sendFollowup({ RecordPersonnelFollowupDelivery: record }, input, {
      ...values,
      result,
    });
  await expect(call('CLOSED')).rejects.toMatchObject({ code: 400 });
  await call('UNRESOLVED');
  expect(record).toHaveBeenCalledWith({
    ...check.mock.calls[0]![0],
    result: 'UNRESOLVED',
  });
  expect(record.mock.calls[0]![0]).toEqual({
    caseId: '01',
    followupId: '002',
    expectedVersion: item.version,
    requestId: '同一次',
    proofRef: '合成说明',
    result: 'UNRESOLVED',
  });
});
