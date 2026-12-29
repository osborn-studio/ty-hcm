// 图47、48的确认、改期、取消、延后、撤销及替代。
import { expect, it } from 'vitest';

import { actionBody, changeProblem, resultHint } from './actions';
import { rowFor } from './detail';

const row = {
  caseId: '009',
  revisionNo: '12',
  version: '03',
  executionVersion: '05',
  generation: '4',
  effectiveOn: '2026-12-24',
};
const change = {
  ...row,
  actions: ['RESCHEDULE_EXIT', 'CANCEL_EXIT'],
  today: '2026-12-23',
};
const restore = { ...row, actions: ['RESTORE_EXIT'], today: '2026-12-27' };

// 执行确认只允许用当前安排和原版，不传自填原因。
it('确认离职只用当前获权安排和执行版本', () => {
  const source = { ...row, actions: ['CONFIRM_EXIT'] };
  expect(actionBody(source, 'CONFIRM_EXIT', {})).toEqual({
    action: 'CONFIRM_EXIT',
    caseId: '009',
    revisionNo: '12',
    expectedVersion: '03',
    executionVersion: '05',
    generation: 4,
  });
  expect(() =>
    actionBody({ ...source, changePending: true }, 'CONFIRM_EXIT', {}),
  ).toThrow();
  expect(() =>
    actionBody({ ...source, executionVersion: '' }, 'CONFIRM_EXIT', {}),
  ).toThrow();
});

// 最后工作日当天仍可以修改。
it('改期不能早于公司当天，审批期间不改变原日期', () => {
  const values = { reason: ' 调整 ', lastDay: '2026-12-23' };
  expect(
    changeProblem(change, 'RESCHEDULE_EXIT', {
      ...values,
      lastDay: '2026-12-22',
    }),
  ).toBe('past');
  expect(actionBody(change, 'RESCHEDULE_EXIT', values)).toMatchObject({
    action: 'RESCHEDULE_EXIT',
    reason: '调整',
    exitChange: { lastDay: '2026-12-23' },
  });
  expect(change.effectiveOn).toBe('2026-12-24');
});

// 取消不能夹带改期或更正。
it('取消必须说明，不带日期，过期未确认先确认', () => {
  expect(changeProblem(change, 'CANCEL_EXIT', { reason: ' ' })).toBe(
    'needReason',
  );
  expect(
    actionBody(change, 'CANCEL_EXIT', {
      reason: '留任',
      lastDay: '2026-12-23',
    }),
  ).not.toHaveProperty('exitChange');
  expect(
    changeProblem({ ...change, today: '2026-12-25' }, 'CANCEL_EXIT', {
      reason: '留任',
    }),
  ).toBe('confirmFirst');
});

// 延后日期以原末日为界而非今天。
it('已离职可补历史，不能提前，办成时再决定是否回待离职', () => {
  const reason = '补录';
  expect(
    changeProblem(restore, 'RESTORE_EXIT', { reason, lastDay: '2026-12-24' }),
  ).toBe('laterOnly');
  expect(
    actionBody(restore, 'RESTORE_EXIT', { reason, lastDay: '2026-12-25' }),
  ).toMatchObject({ exitChange: { lastDay: '2026-12-25' } });
  expect(actionBody(restore, 'REVOKE_EXIT', { reason })).toMatchObject({
    action: 'RESTORE_EXIT',
    exitChange: { revoke: true },
  });
  expect(resultHint({ execution: 'BLOCKED' })).toBe('blockedResult');
  expect(resultHint({ state: 'PENDING' })).toBe('submitted');
  expect(resultHint({ execution: 'CHECKING' })).toBe('unknown');
});

// 替代不能更改原内容。
it('替代申请锁定原单，不允许附换日期和原因', () => {
  const source = { ...row, actions: ['EXIT_REPLACE'] };
  const input = actionBody(source, 'EXIT_REPLACE', {
    reason: '其他',
    lastDay: '2026-12-30',
  });
  expect(input).not.toHaveProperty('exitChange');
  expect(input).not.toHaveProperty('reason');
  expect(input).toMatchObject({
    caseId: '009',
    executionVersion: '05',
    action: 'EXIT_REPLACE',
  });
});

// 接手和撤回走统一审批动作。
it('接手传候选成员，撤回修改只指向关联单', () => {
  const linked = { ...row, caseId: '21', version: '77', generation: '6' };
  const source = { ...row, actions: ['TAKE_OVER', 'WITHDRAW_CHANGE'], linked };
  expect(
    actionBody(source, 'TAKE_OVER', { member: 9, reason: '交接' }),
  ).toMatchObject({ action: 'TAKEOVER', takeoverMemberId: 9 });
  expect(actionBody(source, 'WITHDRAW_CHANGE', {})).toEqual({
    caseId: '21',
    action: 'WITHDRAW',
    expectedVersion: '77',
    revisionNo: '12',
    generation: 6,
  });
});

// 获准经办的更正单。
const link = {
  ...row,
  active: true,
  caseId: '25',
  version: '85',
  actions: ['RECHECK_EXIT'],
};

// 补记恢复核查的对象是关联更正单，不能误提交到原离职安排。
it('按获准补记的关联单核查，历史单不开放', () => {
  const source = rowFor({ ...row, linked: [link] });
  expect(actionBody(source, 'RECHECK_EXIT', {})).toEqual({
    caseId: '25',
    action: 'RECHECK_EXIT',
    expectedVersion: '85',
    revisionNo: '12',
    generation: 4,
  });
  const history = rowFor({ ...row, linked: [{ ...link, active: false }] });
  expect(() => actionBody(history, 'RECHECK_EXIT', {})).toThrow();
});
