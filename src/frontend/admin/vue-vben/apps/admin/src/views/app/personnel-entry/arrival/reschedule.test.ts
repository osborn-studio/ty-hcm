// 图18 计划改期、按实改期及工作台审批。
import { beforeEach, expect, it, vi } from 'vitest';

import { registration } from '../../personnel/approval/registry';
import {
  changes,
  lockCase,
  lockPeriods,
  phase,
  useChange,
} from '../reschedule/change';

// 计划和按实只由后端预览判定。
const api = {
  arrival: {
    PreviewReschedule: vi.fn(),
    SubmitReschedule: vi.fn(),
    ReadReschedule: vi.fn(),
    RecheckRescheduleExpiry: vi.fn(),
    ReadPersonnelArrival: vi.fn(),
  },
};

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  usePersonnel: () => api,
}));

const row = {
  caseId: '70000000000000001',
  revisionId: '003',
  effectiveOn: '2026-12-23',
  actions: ['CHANGE_PLAN'],
};
const day = '2026-12-22';
const actual = {
  actualDay: day,
  state: 'INSPECTED',
  executionState: 'READY',
  actions: ['ACTUAL_DATE'],
};

// 每次均须重读获权动作。
beforeEach(() => {
  vi.resetAllMocks();
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    state: 'NONE',
    executionState: 'READY',
    actions: ['CHANGE_PLAN'],
  });
  api.arrival.PreviewReschedule.mockResolvedValue({ action: 'PLAN' });
});

// 模拟弹窗预览。
async function preview(visit = false) {
  if (visit) api.arrival.ReadPersonnelArrival.mockResolvedValue(actual);
  const model = useChange(row, visit ? day : '');
  model.form.day = day;
  model.form.reason = '本人申请';
  await model.preview();
  return model;
}

// 计划不能转成亲验，改动日期让已取预览失效。
it('计划只提交当前预览和原因，改日、改试用期要重查', async () => {
  const model = await preview();
  expect(model.ready.value).toBe(true);
  model.form.probationEnd = '2027-03-15';
  expect(model.ready.value).toBe(false);
  await model.preview();
  expect(api.arrival.PreviewReschedule).toHaveBeenLastCalledWith(
    expect.objectContaining({ probationEnd: '2027-03-15' }),
  );
  model.form.day = '2026-12-28';
  await model.submit();
  expect(api.arrival.SubmitReschedule).not.toHaveBeenCalled();
});

// 已到但未亲验或预览要求改用另一种办理方式均禁止提交。
it('员工已到不准改计划，按实只认当次实际日与实际预览', async () => {
  api.arrival.ReadPersonnelArrival.mockResolvedValue(actual);
  const plan = await preview();
  expect(plan.ready.value).toBe(false);
  const model = await preview(true);
  expect(model.ready.value).toBe(false);
  api.arrival.PreviewReschedule.mockResolvedValue({ action: 'ACTUAL' });
  await model.preview();
  expect(model.ready.value).toBe(true);
  model.form.day = '2026-12-21';
  await model.preview();
  expect(model.ready.value).toBe(false);
});

// 已锁或缺少新增日期的编制不能送审。
it.each(['WAIT_SEATS', 'WAIT_LOCK', 'BLOCKED', 'CHECK_EXPIRY', 'RETURN_FIRST'])(
  '%s 不送审',
  async (action) => {
    api.arrival.PreviewReschedule.mockResolvedValue({ action });
    const model = await preview(true);
    await model.submit();
    expect(api.arrival.SubmitReschedule).not.toHaveBeenCalled();
    expect(lockPeriods(['lock:77:2026-12-22:2026-12-23', '私密'])).toEqual([
      '2026-12-22 — 2026-12-23',
    ]);
  },
);

// 保留核实日期及结论。
function expectRecheck() {
  expect(api.arrival.RecheckRescheduleExpiry).toHaveBeenCalledWith(
    expect.objectContaining({
      day,
      conclusion: 'EXPIRED',
      reason: '核对有效期',
    }),
  );
}

// 后端省略核验动作时不能打开证件复核。
it('未返回有效期复核动作时入口关闭', async () => {
  api.arrival.PreviewReschedule.mockResolvedValue({ action: 'CHECK_EXPIRY' });
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    executionState: 'READY',
  });
  const model = await preview();
  expect(model.check.value).toBe(false);
});

// 仅授权且已经看过原件的 HR 可以按本次日期追加核验。
it('证件重核按原件展示、新日和结论办理', async () => {
  api.arrival.PreviewReschedule.mockResolvedValue({ action: 'CHECK_EXPIRY' });
  const model = await preview();
  await model.recheck('CURRENT');
  expect(api.arrival.RecheckRescheduleExpiry).not.toHaveBeenCalled();
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    executionState: 'READY',
    actions: ['RECHECK_EXPIRY', 'CHANGE_PLAN'],
  });
  await model.preview();
  await model.recheck('CURRENT');
  expect(api.arrival.RecheckRescheduleExpiry).not.toHaveBeenCalled();
  model.shown.value = true;
  model.form.explanation = '核对有效期';
  await model.recheck('EXPIRED');
  expectRecheck();
});

// 按改期请求原号读取。
function expectLookup(requestId: string) {
  expect(api.arrival.SubmitReschedule).toHaveBeenCalledOnce();
  expect(api.arrival.ReadReschedule).toHaveBeenCalledWith({
    caseId: row.caseId,
    requestId,
  });
}

// 查原请求，不再次提交。两次办理结果不能合并。
it('改期未知按原号查询，改期已落实和入职失败并列', async () => {
  const model = await preview();
  api.arrival.SubmitReschedule.mockRejectedValue({ code: 503 });
  await model.submit();
  await model.submit();
  const requestId = api.arrival.SubmitReschedule.mock.calls[0]?.[0].requestId;
  api.arrival.ReadReschedule.mockResolvedValue({
    requestId,
    state: 'APPLIED',
    entryState: 'BLOCKED',
  });
  await model.guard.query();
  expectLookup(requestId);
  expect(model.result.value).toMatchObject({
    state: 'APPLIED',
    entryState: 'BLOCKED',
  });
  expect(model.ready.value).toBe(false);
});

// 留锁期记录仍由后端重验，409 回读状态后再提示。
it('有锁期依据才在原单登记受阻，不产生改期成功提示', async () => {
  api.arrival.PreviewReschedule.mockResolvedValue({
    action: 'BLOCKED',
    blocks: ['lock:42:2026-12-22:2026-12-23'],
  });
  const model = await preview(true);
  api.arrival.SubmitReschedule.mockRejectedValue({ code: 409 });
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...actual,
    executionState: 'BLOCKED',
  });
  await model.recordLock();
  expect(api.arrival.SubmitReschedule).toHaveBeenCalledOnce();
  expect(model.locked.value).toBe(true);
  expect(model.result.value).toBeUndefined();
});

// 计划后天、今天报到。锁到今天才叫实际日期被锁，只锁明天是变动期间被锁。
it.each([
  ['lock:1:2026-12-22:2026-12-23', 'lockedDay'],
  ['lock:1:2026-12-22:2026-12-24', 'lockedDay'],
  ['lock:1:2026-12-23:2026-12-24', 'lockedSpan'],
  ['私密', 'lockedSpan'],
])('锁期 %s 按 %s 说明', (block, expected) => {
  expect(lockCase([block], '2026-12-22')).toBe(expected);
});

// 审批队列等待处理的改期已经确定提交，不能当作结果未知。
it('改期等待审批时显示审批中', () => {
  expect(phase('PENDING', true)).toBe('approving');
});

// 两阶段同名状态的含义不同。
it('分别解释改期和入职的生效受阻状态', () => {
  expect(phase('APPLIED', true)).toBe('effective');
  expect(phase('BLOCKED', true)).toBe('blockedChange');
  expect(phase('APPLIED', false)).toBe('APPLIED');
  expect(phase('BLOCKED', false)).toBe('BLOCKED');
  expect(phase('NEW_UNKNOWN', true)).toBe('unknown');
});

// 审批同时核对本次试用末日。
it('审批有权时展示试用期的前后变化', () => {
  const trial = {
    before: { date: day, probationEnd: '2027-01-20' },
    after: { probationEnd: '2027-01-21' },
  };
  expect(changes(trial, 'probationEnd')).toEqual({
    before: '2027-01-20',
    after: '2027-01-21',
  });
  expect(registration({ title: '入职改期' })?.key).toBe('ENTRY_DATE');
});

// 工作台只显示审批对照允许的日期。
it('登记改期单，只对照获准日期', () => {
  expect(registration({ kind: 'ENTRY_DATE' })?.route).toBe('PersonnelEntry');
  expect(
    changes({
      before: { date: '2026-12-23', salary: '私密' },
      after: { date: day },
    }),
  ).toEqual({ before: '2026-12-23', after: day });
});
