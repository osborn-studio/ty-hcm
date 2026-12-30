// 图47更新交接、追加更正、改派和人工核对。
import { expect, it, vi } from 'vitest';

import { checklist, entries, followupActions, sendFollowup } from './followup';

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

// 同一事项更正前后的两条记录。
const prior = { ...item, superseded: true };
const next = { ...item, id: '003', priorId: '002', note: '补充核对' };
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
  const note = vi.fn();
  const close = vi.fn();
  const open = { ...task, item: { ...item, status: 'PENDING' } };
  const api = { AddPersonnelFollowupNote: note, ClosePersonnelFollowup: close };
  await sendFollowup(api, { ...open, action: 'NOTE' }, values);
  await sendFollowup(api, { ...open, action: 'CLOSE' }, values);
  expect(note).toHaveBeenCalledWith({
    ...close.mock.calls[0]?.[0],
    noteKey: '同一次',
  });
  expect(close.mock.calls[0]?.[0]).toMatchObject({
    followupId: '002',
    expectedEdition: '3',
    proofRef: '合成说明',
  });
});

// 可改派的合成人选。
const source = {
  ...item,
  status: 'PENDING',
  actions: ['REASSIGN'],
  candidates: [{ memberId: '04', name: '合成同事' }],
};
// 改派只允许获权候选人。
it('改派只传获选成员，未授权或错误候选不发送', async () => {
  const reassign = vi.fn();

  const call = (ownerMemberId: string) =>
    sendFollowup(
      { ReassignPersonnelFollowup: reassign },
      { ...task, item: source, action: 'REASSIGN' },
      { ...values, ownerMemberId },
    );
  await expect(call('05')).rejects.toMatchObject({ code: 400 });
  await call('04');
  expect(reassign).toHaveBeenCalledTimes(1);
  expect(reassign.mock.calls[0]?.[0]).toMatchObject({
    ownerMemberId: '04',
    expectedVersion: item.version,
  });
});

// 人工核查用同一事项和同一份证据。
function manual() {
  const check = vi.fn();
  const record = vi.fn();
  const sourceItem = {
    ...item,
    actions: ['MANUAL_RESULT', 'MANUAL_CHECK'],
    status: 'PENDING',
    routing: 'DELIVERY',
  };
  const input = { ...task, item: sourceItem, action: 'MANUAL_RESULT' };
  const api = {
    ManualCheckPersonnelFollowup: check,
    RecordPersonnelFollowupDelivery: record,
  };
  return { check, record, input, api };
}

// 未查清只登记核对证据，有明确结果才带回执。
it('核对与结果沿用事项版本，不对未知结果猜回执', async () => {
  const { check, record, input, api } = manual();
  await sendFollowup(api, { ...input, action: 'MANUAL_CHECK' }, values);
  const call = (result: string) =>
    sendFollowup(api, input, { ...values, result });
  await expect(call('CLOSED')).rejects.toMatchObject({ code: 400 });
  await call('UNRESOLVED');
  expect(record).toHaveBeenCalledWith({
    ...check.mock.calls[0]?.[0],
    result: 'UNRESOLVED',
  });
  expect(record.mock.calls[0]?.[0]).toEqual({
    caseId: '01',
    followupId: '002',
    expectedVersion: item.version,
    requestId: '同一次',
    proofRef: '合成说明',
    result: 'UNRESOLVED',
  });
});

// 已批准的清单在确认前也须可读，不能据此生成可办理跟进件。
const approved = {
  title: '合成清单',
  ownerName: '原负责人',
  note: '原说明',
  completed: false,
};
it('待离职原清单显示未完与已核完，不显示跟进动作', () => {
  const handovers = [approved, { ...approved, completed: true }];
  const rows = checklist({ handovers });
  expect(entries(rows).map((x) => x.state)).toEqual(['PENDING', 'CLOSED']);
  expect(entries(rows)[0]).toMatchObject({
    title: approved.title,
    owner: approved.ownerName,
  });
  expect(followupActions({ ...rows[0], actions: ['NOTE'] })).toEqual([]);
});

// 跟进件同一编号只出现一次，不借原清单回显失权的负责人姓名。
it('按跟进号衔接当前状态与候选，保留更正前件和不需跟进的已办项', () => {
  const handovers = [
    { ...approved, followupId: source.id },
    { ...approved, completed: true },
  ];
  const rows = checklist({
    handovers,
    items: [{ ...prior, id: '01' }, source],
  });
  expect(rows).toHaveLength(3);
  expect(rows[0]?.superseded).toBe(true);
  expect(rows[1]).toMatchObject({
    ...source,
    title: approved.title,
    note: approved.note,
  });
  expect(rows[1]?.ownerName).toBeUndefined();
  expect(followupActions(rows[1] ?? {})).toEqual(['REASSIGN']);
  expect(entries(rows)[2]?.state).toBe('CLOSED');
});

// 只有人工办结后的依据才是可阅读的业务文字。
it('原项与更正各自显示办结说明，系统依据和未办结引用不展示', () => {
  const rows = entries([
    { ...prior, proofRef: '原办结说明' },
    { ...next, proofRef: '新办结说明' },
    { ...item, routing: 'SYSTEM', proofRef: '内部编号' },
    { ...item, status: 'PENDING', proofRef: '尚未结清' },
  ]);
  expect(rows.map((row) => row.note)).toEqual([
    '原办结说明',
    '补充核对 · 新办结说明',
    undefined,
    undefined,
  ]);
});
