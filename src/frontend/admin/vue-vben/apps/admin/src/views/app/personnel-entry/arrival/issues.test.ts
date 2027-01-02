// 图18 报到消息、资料不符和核实记录不得相互覆盖。
import { beforeEach, expect, it, vi } from 'vitest';

import { choices, unresolved, visited } from './arrival';
import { lockSpans, needsCorrection, useIssues } from './issues';
import { useArrival } from './workflow';

// 经办人在店外收到消息，不能代签现场亲验。
const api = {
  arrival: {
    ReadPersonnelArrival: vi.fn(),
    ReportPersonnelArrival: vi.fn(),
    InspectPersonnelArrival: vi.fn(),
    VerifyPersonnelArrival: vi.fn(),
    RecordPersonnelArrivalMessage: vi.fn(),
    RecordPersonnelArrivalObjection: vi.fn(),
    ArrivalNotices: vi.fn(),
  },
  verify: { ReadEntryVerification: vi.fn() },
  approval: {},
};

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  usePersonnel: () => api,
}));

const row = {
  caseId: '19',
  revisionId: '007',
  progress: '待到岗',
  actions: ['VERIFY_DATE'],
};
const mismatch = { kind: 'MISMATCH', id: '001', pending: true };
const message = { kind: 'MESSAGE', id: '002', pending: true };
const detail = {
  caseId: row.caseId,
  version: '03',
  executionState: 'READY',
  state: 'MESSAGE',
  actions: ['MESSAGE', 'VERIFY_DATE', 'NOTICES'],
  facts: [mismatch, message],
};

// 纯虚构的消息和异议。
beforeEach(() => {
  vi.resetAllMocks();
  api.arrival.ReadPersonnelArrival.mockResolvedValue(detail);
  api.arrival.ArrivalNotices.mockResolvedValue({
    changedAt: ['2026-12-24T04:00:00Z'],
  });
});

// 现场报到推进原单版本。
function reportBeforeMismatch(actions: string[]) {
  const ready = { ...detail, state: 'NONE', actions, facts: [] };
  api.arrival.ReadPersonnelArrival.mockResolvedValueOnce(ready)
    .mockResolvedValueOnce({
      ...ready,
      state: 'REPORTED',
      version: '04',
      actualDay: '2026-12-23',
    })
    .mockResolvedValue({ ...ready, state: 'REPORTED', facts: [mismatch] });
  api.verify.ReadEntryVerification.mockResolvedValue({
    stage: 'ARRIVAL',
    target: { ...row, version: detail.version },
  });
}

// 只有查验人可以开亲验资料，当场对不上先保留实到和出勤交接。
it('对不上通知经办，完成报到后不再允许未入职', async () => {
  const actions = ['MISMATCH', 'NO_SHOW', 'ARRIVED', 'REPORT'];
  const flow = useArrival({ ...row, actions });
  const issues = useIssues(flow);
  reportBeforeMismatch(actions);
  await flow.load();
  Object.assign(flow.form, { day: '2026-12-23', source: '签到簿' });
  await issues.mismatch(' 证件号码不同 ');
  expect(api.arrival.RecordPersonnelArrivalObjection).toHaveBeenCalledWith(
    expect.objectContaining({
      expectedVersion: '04',
      kind: 'MISMATCH',
      reason: '证件号码不同',
    }),
  );
  expect(flow.options.value.absent).toBe(false);
  expect(api.arrival.InspectPersonnelArrival).not.toHaveBeenCalled();
});

// 记录消息不能混入实际到店日期。
it('只记录收到的消息和来源，不写成实到或亲验', async () => {
  const flow = useArrival(row);
  const issues = useIssues(flow);
  await flow.load();
  await issues.notices();
  expect(issues.changed.value).toHaveLength(1);
  await issues.message('2026-12-23', ' 乙店电话 ');
  const body = api.arrival.RecordPersonnelArrivalMessage.mock.calls[0]?.[0];
  expect(body).toMatchObject({
    reportedDay: '2026-12-23',
    sourceRef: '乙店电话',
  });
  expect(body).not.toHaveProperty('actualDay');
  expect(api.arrival.ReportPersonnelArrival).not.toHaveBeenCalled();
  expect(api.verify.ReadEntryVerification).not.toHaveBeenCalled();
});

// 先接手再核实，原经办失效不能继续办理。
it('无通知权限或须接手时不请求通知、不代核', async () => {
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...detail,
    actions: ['VERIFY_DATE'],
    takeoverRequired: true,
  });
  const flow = useArrival(row);
  const issues = useIssues(flow);
  await flow.load();
  await issues.notices();
  await issues.resolve(mismatch, 'VERIFY', '需改');
  expect(api.arrival.ArrivalNotices).not.toHaveBeenCalled();
  expect(api.arrival.VerifyPersonnelArrival).not.toHaveBeenCalled();
});

// 核实结论仅指向原事实。
function expectResolution(
  facts: { id?: string; kind: string; priorId?: string }[],
) {
  expect(
    needsCorrection([...facts, { kind: 'VERIFY', priorId: mismatch.id }]),
  ).toBe(true);
  expect(
    needsCorrection([...facts, { kind: 'VERIFY', priorId: message.id }]),
  ).toBe(false);
  expect(
    unresolved({
      facts: [...facts, { kind: 'INVALID', priorId: mismatch.id }],
    }),
  ).toBe(false);
}

// 核实一条不影响另一条。
it('核实资料有误转终止重填，消息失效不能消除资料异议', async () => {
  const flow = useArrival(row);
  const issues = useIssues(flow);
  await flow.load();
  const facts = [mismatch, message, { kind: 'INVALID', priorId: message.id }];
  expect(unresolved({ facts })).toBe(true);
  expect(visited({ facts })).toBe(false);
  await issues.resolve(mismatch, 'VERIFY', '修正资料');
  expect(api.arrival.VerifyPersonnelArrival).toHaveBeenCalledWith(
    expect.objectContaining({
      arrivalId: '001',
      result: 'VERIFY',
      reason: '修正资料',
    }),
  );
  expectResolution(facts);
});

// 锁期依据只给日期，凭据等内部键即使传来也不带出。
it('原单受阻只取每把锁的起止日期', () => {
  const locks = [
    { business: 'ENTRY', from: '2026-12-22', until: '2026-12-24' },
    { business: 'ENTRY', from: '2026-12-22', until: '2026-12-24', id: '私密' },
    { business: 'HCM_PER', from: '2026-12-22' },
    { business: 'ENTRY', from: '私密' },
  ];
  const raw = JSON.stringify({ from: '2026-12-22', locks });
  // 同一段日期只写一次，没有止日的保留为空。
  expect(lockSpans(raw)).toEqual([
    { from: '2026-12-22', until: '2026-12-24' },
    { from: '2026-12-22', until: undefined },
  ]);
  // 没有锁或读不懂时不编日期。
  expect(lockSpans('{"from":"2026-12-22","locks":null}')).toEqual([]);
  expect(lockSpans('私密')).toEqual([]);
  expect(lockSpans()).toEqual([]);
});

// 不允许在有未结消息冲突时按计划办成。
it('已查验后收到不同日报到消息，先核实', () => {
  const input = { day: '2026-12-22', matched: true };
  const state = {
    ...detail,
    actions: ['ARRIVED'],
    actualDay: input.day,
    state: 'INSPECTED',
    facts: [{ ...message, reportedDay: '2026-12-23' }],
  };
  expect(
    choices(
      { ...row, effectiveOn: input.day },
      { stage: 'ARRIVAL', mode: 'SELF' },
      state,
      input,
    ).arrive,
  ).toBe(false);
});
