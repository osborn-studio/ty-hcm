// 到岗的每个写入步骤独立受理，失去响应只查当次结果。
import { beforeEach, expect, it, vi } from 'vitest';

import { photoAccess } from './arrival';
import { useArrival } from './workflow';

// 请求和办理结果均用合成数据。
const api = {
  arrival: {
    ReadPersonnelArrival: vi.fn(),
    ReportPersonnelArrival: vi.fn(),
    InspectPersonnelArrival: vi.fn(),
  },
  verify: { ReadEntryVerification: vi.fn() },
  approval: {
    PreviewPersonnelApproval: vi.fn(),
    ChangePersonnelApproval: vi.fn(),
  },
};

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  usePersonnel: () => api,
}));

const row = {
  actions: ['ARRIVED', 'ACTUAL_DATE', 'NO_SHOW'],
  progress: '待到岗',
  caseId: '9007199254740993',
  revisionId: '010', // 已批修订
  revisionNo: '02',
  version: '008',
  effectiveOn: '2026-12-23',
  executionVersion: '09',
  generation: '2',
};
const detail = {
  caseId: row.caseId,
  version: '003',
  executionState: 'READY',
  businessDay: row.effectiveOn,
};
const reported = {
  ...detail,
  version: '004',
  actualDay: row.effectiveOn,
  state: 'REPORTED',
  facts: [{ id: '007', kind: 'REPORT', actualDay: row.effectiveOn }],
};

// 默认返回原始待到岗状态。
beforeEach(() => {
  vi.resetAllMocks();
  api.verify.ReadEntryVerification.mockResolvedValue({
    stage: 'ARRIVAL',
    mode: 'SELF',
    target: {
      caseId: row.caseId,
      revisionId: row.revisionId,
      version: detail.version,
    },
  });
  api.arrival.ReadPersonnelArrival.mockResolvedValue(detail);
  api.approval.PreviewPersonnelApproval.mockResolvedValue({
    proof: '本次确认',
  });
  api.approval.ChangePersonnelApproval.mockResolvedValue({
    execution: 'APPLIED',
  });
});

// 获权查验人当场核对。
async function open() {
  const flow = useArrival(row);
  await flow.load();
  Object.assign(flow.form, {
    day: row.effectiveOn,
    matched: true,
    source: '门店签到簿',
  });
  return flow;
}

// 报到和亲验使用不同的版本。
function expectVisit() {
  expect(api.arrival.ReportPersonnelArrival).toHaveBeenCalledWith(
    expect.objectContaining({
      expectedVersion: '003',
      sourceRef: '门店签到簿',
    }),
  );
  expect(api.arrival.InspectPersonnelArrival).toHaveBeenCalledWith(
    expect.objectContaining({
      arrivalId: '007',
      expectedVersion: '004',
      match: true,
    }),
  );
}

// 先报到再以报到后版本亲验，正式执行用原审批版本。
it('报到和亲验成功后才预览并执行入职', async () => {
  const flow = await open();
  api.arrival.ReportPersonnelArrival.mockResolvedValue({ arrivalId: '007' });
  api.arrival.ReadPersonnelArrival.mockResolvedValueOnce(
    reported,
  ).mockResolvedValue({ ...reported, state: 'INSPECTED' });
  api.arrival.InspectPersonnelArrival.mockResolvedValue({ kind: 'INSPECT' });
  await flow.confirm();
  expectVisit();
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledWith(
    expect.objectContaining({
      action: 'DISPATCH',
      proof: '本次确认',
      expectedVersion: '008',
      executionVersion: '09',
    }),
  );
  expect(flow.result.value).toBe('APPLIED');
  expect(flow.options.value.inspect).toBe(false);
});

// 模拟提前到岗后的锁期判定。
function earlyVisit(day: string, locked: boolean) {
  const arrival = { ...reported, actualDay: day };
  api.arrival.ReadPersonnelArrival.mockResolvedValueOnce(
    arrival,
  ).mockResolvedValue({ ...arrival, state: 'INSPECTED' });
  api.arrival.InspectPersonnelArrival.mockResolvedValue({
    kind: 'INSPECT',
    issue: locked ? 'PER_PERIOD_LOCK' : '',
  });
}

// 按实改期必须先记录到店和亲验，亲验已锁时停止。
it.each([true, false])(
  '亲验后按实改期，锁定为 %s 时不再取证件',
  async (locked) => {
    const flow = await open();
    const day = '2026-12-22';
    flow.form.day = day;
    earlyVisit(day, locked);
    await flow.confirm();
    expect(flow.result.value).toBe(locked ? 'LOCKED' : '');
    expect(flow.inspected.value).toBe(!locked);
    expect(api.approval.PreviewPersonnelApproval).not.toHaveBeenCalled();
    if (locked) {
      expect(flow.options.value.inspect).toBe(false);
      expect(api.arrival.ReadPersonnelArrival).toHaveBeenCalledTimes(2);
    }
  },
);

// 未入职须另行确认原因。
it('未入职只送有理由的核准动作', async () => {
  const flow = await open();
  api.approval.ChangePersonnelApproval.mockResolvedValue({
    state: 'CANCELLED',
  });
  await flow.absent(' 本人告知不来 ');
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledWith(
    expect.objectContaining({ action: 'NO_SHOW', reason: '本人告知不来' }),
  );
  expect(api.arrival.ReportPersonnelArrival).not.toHaveBeenCalled();
  expect(flow.result.value).toBe('CANCELLED');
});

// 按原号模拟未入职回执。
function absenceReceipt() {
  const requestId =
    api.approval.ChangePersonnelApproval.mock.calls[0]?.[0]?.requestId;
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    executionState: 'TERMINATED',
    releasedSeats: true,
  });
  return requestId;
}

// 到岗详情收回操作后，列表旧动作不再有效。
it('当前动作优先于旧列表，未入职回查只看本人结果', async () => {
  const onlyAbsent = { ...detail, actions: ['NO_SHOW'] };
  api.arrival.ReadPersonnelArrival.mockResolvedValue(onlyAbsent);
  const flow = await open();
  expect(flow.options.value.actual).toBe(false);
  expect(api.verify.ReadEntryVerification).not.toHaveBeenCalled();
  api.approval.ChangePersonnelApproval.mockRejectedValue({ code: 503 });
  await flow.absent('电话确认未到店');
  const requestId = absenceReceipt();
  await flow.guard.query();
  expect(api.arrival.ReadPersonnelArrival).toHaveBeenLastCalledWith({
    caseId: row.caseId,
    requestId,
    resultOnly: true,
  });
  expect(flow.result.value).toBe('CANCELLED');
  expect(flow.receipt.value.releasedSeats).toBe(true);
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledOnce();
});

// 仅该次请求的报到已查实。
function reportReceipt() {
  const requestId =
    api.arrival.ReportPersonnelArrival.mock.calls[0]?.[0].requestId;
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...reported,
    facts: [{ kind: 'REPORT', requestId, id: '007' }],
  });
}

// 收不到回执，换动作也不得写入。
it('结果未知时只能按本人请求查事实，不重复报到', async () => {
  const flow = await open();
  api.arrival.ReportPersonnelArrival.mockRejectedValue(new Error('响应中断'));
  await flow.confirm();
  expect(flow.guard.pending.value).toBe(true);
  await flow.absent('不来');
  await flow.confirm();
  await flow.guard.query();
  expect(flow.guard.pending.value).toBe(true);
  reportReceipt();
  await flow.guard.query();
  expect(flow.guard.pending.value).toBe(false);
  expect(api.arrival.ReportPersonnelArrival).toHaveBeenCalledOnce();
  expect(api.arrival.InspectPersonnelArrival).not.toHaveBeenCalled();
  expect(api.approval.ChangePersonnelApproval).not.toHaveBeenCalled();
});

// 已受理但办理中断，回执带有最新的执行版本。
function interrupted() {
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...reported,
    state: 'INSPECTED',
  });
  api.approval.ChangePersonnelApproval.mockResolvedValueOnce({
    execution: 'CHECKING',
    executionVersion: '10',
  });
}

// 后端确认没办成后，本人该次请求读到受阻。
function stuck() {
  const read = api.arrival.ReadPersonnelArrival;
  read.mockResolvedValueOnce({ executionState: 'CHECKING' });
  read.mockResolvedValue({ executionState: 'BLOCKED' });
}

// 只按原单核实有没有生效，不再发第二次到岗。
it('已受理却没有结果的，查询时按原单核实一次', async () => {
  const flow = await open();
  interrupted();
  await flow.confirm();
  expect(flow.guard.pending.value).toBe(true);
  stuck();
  await flow.guard.query();
  const submit = api.approval.ChangePersonnelApproval;
  expect(submit).toHaveBeenCalledTimes(2);
  const [sent, check] = submit.mock.calls.map(([body]) => body);
  expect(check).toMatchObject({ action: 'CHECK', executionVersion: '10' });
  expect(check.requestId).not.toBe(sent.requestId);
  // 预览带请求号会被后端拒绝。
  const previews = api.approval.PreviewPersonnelApproval.mock.calls;
  expect(previews).toHaveLength(2);
  for (const [body] of previews) expect(body).not.toHaveProperty('requestId');
  expect(flow.result.value).toBe('BLOCKED');
  expect(flow.guard.pending.value).toBe(false);
});

// 没有回执就不知道办理是否还在进行，只能读结果。
it('到岗回执没收到时只读结果，不核实也不重发', async () => {
  const flow = await open();
  interrupted();
  api.approval.ChangePersonnelApproval.mockReset().mockRejectedValue(
    new Error('响应中断'),
  );
  await flow.confirm();
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    executionState: 'CHECKING',
  });
  await flow.guard.query();
  await flow.guard.query();
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledOnce();
  expect(flow.guard.pending.value).toBe(true);
});

// 无权核实或核实失败都不改变待核，再次查询沿用同一请求号。
it('核实没成功时仍待核，再查沿用原核实请求', async () => {
  const flow = await open();
  interrupted();
  await flow.confirm();
  const submit = api.approval.ChangePersonnelApproval;
  submit.mockReset().mockRejectedValueOnce({ code: 503 });
  submit.mockResolvedValue({ execution: 'BLOCKED' });
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    executionState: 'CHECKING',
  });
  await flow.guard.query();
  expect(flow.guard.pending.value).toBe(true);
  await flow.guard.query();
  const [first, second] = submit.mock.calls.map(([body]) => body);
  expect(second.requestId).toBe(first.requestId);
});

// 超过一分钟才提示下一步，查清后收起。
it('结果未明超过一分钟后给出下一步，查清后不再提示', async () => {
  vi.useFakeTimers();
  try {
    const flow = await open();
    interrupted();
    await flow.confirm();
    vi.advanceTimersByTime(59_000);
    expect(flow.guard.stalled.value).toBe(false);
    vi.advanceTimersByTime(1000);
    expect(flow.guard.stalled.value).toBe(true);
    stuck();
    await flow.guard.query();
    expect(flow.guard.stalled.value).toBe(false);
  } finally {
    vi.useRealTimers();
  }
});

// 页面实际点击未入职后要在本次保存结束时回读已释放的编制。
it('未入职成功立即按原号读回确认人和编制', async () => {
  const flow = await open();
  api.approval.ChangePersonnelApproval.mockResolvedValue({
    state: 'CANCELLED',
  });
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    executionState: 'TERMINATED',
    releasedSeats: true,
    confirmedBy: '虚构甲',
  });
  await flow.absent('不来');
  expect(flow.receipt.value).toMatchObject({
    confirmedBy: '虚构甲',
    releasedSeats: true,
  });
});

// 亲验超时后查回本人原件查验事实，下一步只执行入职。
it('已查到本次亲验不得重新亲验', async () => {
  api.arrival.ReadPersonnelArrival.mockResolvedValue(reported);
  // 已报到的原件使用受理报到后的版本。
  api.verify.ReadEntryVerification.mockResolvedValue({
    stage: 'ARRIVAL',
    mode: 'SELF',
    target: {
      caseId: row.caseId,
      revisionId: row.revisionId,
      version: reported.version,
    },
  });
  const flow = await open();
  api.arrival.InspectPersonnelArrival.mockRejectedValue({ code: 503 });
  await flow.confirm();
  const requestId =
    api.arrival.InspectPersonnelArrival.mock.calls[0]?.[0].requestId;
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...reported,
    state: 'INSPECTED',
    facts: [...reported.facts, { kind: 'INSPECT', requestId }],
  });
  await flow.guard.query();
  expect(api.approval.ChangePersonnelApproval).not.toHaveBeenCalled();
  await flow.confirm();
  expect(api.arrival.InspectPersonnelArrival).toHaveBeenCalledOnce();
  expect(flow.result.value).toBe('APPLIED');
});

// 已报到的原单重开窗口，后端拒绝第二次签署。
async function reopened(facts: object[], checkState?: string) {
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...reported,
    state: 'INSPECTED',
    checkState,
    facts: [...reported.facts, ...facts],
  });
  api.verify.ReadEntryVerification.mockResolvedValue({
    stage: 'ARRIVAL',
    mode: 'SELF',
    target: {
      caseId: row.caseId,
      revisionId: row.revisionId,
      version: reported.version,
    },
  });
  api.arrival.InspectPersonnelArrival.mockRejectedValue({ code: 409 });
  const flow = await open();
  await flow.confirm();
  return flow;
}

// 同名判异后另开窗口接着办，本人的亲验仍有效。
it('重开窗口沿用本人有效亲验，直接执行入职', async () => {
  const flow = await reopened([
    { id: '008', kind: 'INSPECT', requestId: 'visit-1' },
  ]);
  expect(api.arrival.InspectPersonnelArrival).not.toHaveBeenCalled();
  expect(flow.result.value).toBe('APPLIED');
});

// 他人的签署和已作废的签署都不能当作本人本次亲验。
it.each([
  ['他人亲验', { id: '008', kind: 'INSPECT' }, undefined],
  [
    '已作废亲验',
    { id: '008', kind: 'INSPECT', requestId: 'visit-1' },
    'INVALID',
  ],
] as const)('%s不能跳过本次查验', async (_, fact, checkState) => {
  const flow = await reopened([fact], checkState);
  expect(api.arrival.InspectPersonnelArrival).toHaveBeenCalledOnce();
  expect(api.approval.ChangePersonnelApproval).not.toHaveBeenCalled();
  expect(flow.result.value).toBe('');
});

// 预览证明变化不代表用户换了一次办理。
it('同一未入职重试更新预览但不更换原请求号', async () => {
  const flow = await open();
  api.approval.PreviewPersonnelApproval.mockResolvedValueOnce({
    proof: '初次',
  }).mockResolvedValueOnce({ proof: '更新' });
  const submit = api.approval.ChangePersonnelApproval;
  submit
    .mockRejectedValueOnce({ code: 429 })
    .mockResolvedValueOnce({ state: 'CANCELLED' });
  await flow.absent('本人不来');
  await flow.absent('本人不来');
  const requestId = submit.mock.calls[0]?.[0].requestId;
  expect(requestId).toBeTruthy();
  expect(submit).toHaveBeenLastCalledWith(
    expect.objectContaining({ requestId, proof: '更新' }),
  );
});

// 保存失败不重置输入，已知失败重试沿用原号。
it('已知失败保留输入，版本冲突先重读', async () => {
  const flow = await open();
  const send = api.arrival.ReportPersonnelArrival;
  send
    .mockRejectedValueOnce({ code: 400 })
    .mockRejectedValueOnce({ code: 409 });
  await flow.confirm();
  await flow.confirm();
  expect(send.mock.calls[0]?.[0].requestId).toBeTruthy();
  expect(send.mock.calls[0]?.[0].requestId).toBe(
    send.mock.calls[1]?.[0].requestId,
  );
  expect(flow.form.source).toBe('门店签到簿');
  expect(flow.guard.conflict.value).toBe(true);
  await flow.confirm();
  expect(send).toHaveBeenCalledTimes(2);
});

// 控制合成网络请求的结束时刻。
function delayed() {
  let finish = () => {};
  const pending = new Promise<void>((resolve) => {
    finish = resolve;
  });
  return { finish, pending };
}

// 本人实物查验与电子原件回执分别记录，不让报到抢先把回执版本改掉。
it('证件展示回执尚在传送时不能报到，回执结束后恢复现场查验', async () => {
  const flow = await open();
  const { finish, pending: receipt } = delayed();
  const photo = photoAccess(
    () => true,
    async () => ({}),
    () => receipt,
    flow.trackPhoto,
  );
  const sending = photo.shown('合成查阅凭据');
  expect(flow.options.value.arrive).toBe(false);
  expect(api.arrival.ReportPersonnelArrival).not.toHaveBeenCalled();
  finish();
  await sending;
  expect(flow.options.value.arrive).toBe(true);
});

// 同时读取多面证件，单个失败不能提前放行或永久锁住现场办理。
it('两面原件都结束传送后才解除暂缓，电子件失败不伪造已看记录', async () => {
  const flow = await open();
  const shown = vi.fn();
  const read = vi.fn().mockRejectedValue(new Error('读取失败'));
  const { finish, pending } = delayed();
  const front = photoAccess(() => true, read, shown, flow.trackPhoto);
  const back = photoAccess(
    () => true,
    () => pending,
    shown,
    flow.trackPhoto,
  );
  const waiting = back.read();
  await expect(front.read()).rejects.toThrow('读取失败');
  expect(flow.options.value.arrive).toBe(false);
  finish();
  await waiting;
  expect(flow.options.value.arrive).toBe(true);
  expect(shown).not.toHaveBeenCalled();
});

// 改期终态不改变查验用途，审批修订、原单、执行三个版本不能混用。
const revised = { ...row, revisionId: '010', docketVersion: detail.version };
const target = {
  caseId: row.caseId,
  revisionId: '010',
  version: detail.version,
};
it.each([
  'ARRIVAL_PLAN',
  'DATE_APPROVED',
  'DATE_RETURNED',
  'DATE_WITHDRAWN',
  'DATE_STOPPED',
])('%s 使用最新原单重新亲验', async (stage) => {
  api.verify.ReadEntryVerification.mockResolvedValue({
    stage,
    target,
    mode: 'SELF',
  });
  const flow = useArrival(revised);
  await flow.load();
  expect(flow.options.value.inspect).toBe(true);
  expect(flow.options.value.arrive).toBe(false);
  expect(api.verify.ReadEntryVerification).toHaveBeenCalledWith({
    caseId: row.caseId,
    purpose: 'ARRIVAL',
  });
});

// 在审、旧原单或另一版未经本页确认，拒绝沿用原件与查验结果。
it.each([
  ['DATE_PENDING', target],
  ['ARRIVAL', { ...target, version: row.version }],
  ['DATE_APPROVED', { ...target, revisionId: '009' }],
  ['DATE_STOPPED', { ...target, version: row.executionVersion }],
] as const)('版本不符或%s在审不能查验', async (stage, value) => {
  api.verify.ReadEntryVerification.mockResolvedValue({
    stage,
    target: value,
    mode: 'SELF',
  });
  const flow = useArrival(revised);
  await flow.load();
  expect(flow.guard.conflict.value).toBe(true);
  expect(flow.options.value.inspect).toBe(false);
});

// 同名核对和原经办授权失效都要先由别人处理，即使预览冲突也要写清办理办法。
it.each([
  ['PER_NAME_RECHECK', 'nameRecheck'],
  ['PER_ENTRY_OWNER_LAPSED', 'ownerLapsed'],
])('%s 先说明找谁处理，同时锁住旧版操作', async (reason, text) => {
  const flow = await open();
  await flow.guard.run(async () => {
    throw Object.assign(new Error('待他人处理'), { code: 409, reason });
  });
  expect(flow.guard.conflict.value).toBe(true);
  expect(flow.guard.error.value).toContain(text);
  expect(flow.options.value.inspect).toBe(false);
});
