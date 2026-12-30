// 图45关联申请、清除日期与图46原稿回读。
import { expect, it, vi } from 'vitest';

import {
  canSubmit,
  latestDraft,
  linkProgress,
  prepareEmployee,
  responsibleChoices,
  resume,
  retention,
  rowFor,
} from './detail';
import { actionsFor } from './list';

const row = {
  caseId: '004',
  revisionId: '123',
  revisionNo: '3',
  version: '8',
  effectiveOn: '2026-12-24',
};
const employee = {
  employmentNo: '01',
  employmentVersion: '11',
  actions: ['exit'],
  actionObjects: { exit: '甲店' },
  exitOptions: {
    businessDay: '2026-12-21',
    latestChange: '2026-12-12',
    lockedThrough: '2026-12-15',
    owners: [{ name: '合成同事', owner: '0012' }, { owner: '003' }],
  },
};
const exit = {
  employmentNo: '01',
  explanation: '原说明',
  lastDay: '2026-12-24',
  reason: 'OTHER',
  handovers: [],
};

// 公司核定锁期与交接负责人。
it('采用服务端最近变动、锁定日与候选，缺姓名不展示', () => {
  const person = prepareEmployee(employee);
  expect(person.latestChange).toBe('2026-12-12');
  expect(person.locks?.[0]?.to).toBe('2026-12-15');
  expect(responsibleChoices(person)).toEqual([
    { value: '0012', label: '合成同事' },
  ]);
});

// 原稿按员工与实际版本回填。
it('继续填写只能用同一员工的原稿', () => {
  expect(resume({ draft: { exit }, employee }).original?.explanation).toBe(
    '原说明',
  );
  expect(() =>
    resume({
      draft: { exit },
      employee: { ...employee, employmentNo: '变更' },
    }),
  ).toThrow();
});

// 409 重新核对当前页和版本，不自动应用。
it('并发修改时先看最新版本和正文', async () => {
  const read = vi.fn().mockResolvedValue({ draft: { exit }, employee });
  const latest = await latestDraft(
    row,
    async () => [{ ...row, version: '9', actions: ['EDIT'] }],
    read,
  );
  expect(read).toHaveBeenCalledWith({
    caseId: '004',
    revisionId: '123',
    revisionNo: '3',
    expectedVersion: '9',
  });
  expect(latest.row.version).toBe('9');
  expect(latest.original.explanation).toBe('原说明');
  await expect(latestDraft(row, async () => [], read)).rejects.toMatchObject({
    code: 409,
  });
  expect(read).toHaveBeenCalledTimes(1);
});

// 在办的改期。
const active = {
  caseId: '0045',
  kind: 'RESCHEDULE_EXIT',
  active: true,
  actions: ['WITHDRAW'],
};
// 只对本次在途修改提供撤回。
it('在办关联申请锁定原单，历史行没有第二次撤回入口', () => {
  const raw = {
    ...row,
    businessDay: '2026-12-25',
    actions: ['CONFIRM_EXIT', 'FOLLOWUP'],
    linked: [active],
  };
  const current = rowFor(raw);
  expect(current.today).toBe('2026-12-25');
  expect(current.linked?.caseId).toBe('0045');
  expect(actionsFor(current)).toEqual(['FOLLOWUP', 'WITHDRAW_CHANGE']);
  expect(
    actionsFor(rowFor({ ...raw, linked: [{ ...active, active: false }] })),
  ).toEqual(['CONFIRM_EXIT', 'FOLLOWUP']);
});

// 时间或暂缓原因只能来自后台。
it('未结优先显示暂缓原因，不能自行估计清除时间', () => {
  expect(retention({ purgeOn: '2027-06-24', purgeHold: '工资待核' })).toEqual({
    key: 'reasonForHold',
    value: '工资待核',
  });
  expect(retention({ purgeOn: '2027-06-24' })).toEqual({
    key: 'purgeOn',
    value: '2027-06-24',
  });
  expect(retention({})).toBeUndefined();
});

// 编辑与送审是两个不同的授权。
it('已有草稿获权修改不等于可以送审', () => {
  expect(canSubmit({ actions: ['EDIT'] })).toBe(false);
  expect(canSubmit({ actions: ['EDIT', 'SUBMIT'] })).toBe(true);
  expect(canSubmit()).toBe(true);
});

// 当日工作不可读时不得从原稿自行补全员工资料。
it('草稿缺少当日工作时停止回填', () => {
  expect(() => resume({ draft: { exit } })).toThrow();
});

// 同根的离职原单不等于本次在办的修改申请。
it('区分关联原单和在办改期，分别展示审批和执行进度', () => {
  const source = { ...active, kind: 'EXIT', caseId: '002' };
  const current = rowFor({ ...row, linked: [source, active] });
  expect(current.linked?.caseId).toBe('0045');
  expect(current.history).toEqual([source, active]);
  expect(rowFor({ ...row, linked: [source] }).changePending).toBe(false);
  expect(linkProgress({ state: 'APPROVED', execution: 'BLOCKED' })).toEqual([
    'APPROVED',
    'BLOCKED',
  ]);
  expect(linkProgress({ state: 'PENDING' })).toEqual(['PENDING']);
});

// 退回生成新修订后，继续填写只接受该修订的离职正文。
it('退回原稿回填末日、原因和交接内容，重新读取当日可选负责人', () => {
  const handovers = [
    { title: '交钥匙', note: '待归还', owner: '0012', completed: false },
  ];
  const draft = { exit: { ...exit, handovers } };
  const { original, person } = resume({ draft, employee, day: '2026-12-21' });
  expect(original).toEqual({
    lastDay: exit.lastDay,
    reason: exit.reason,
    explanation: exit.explanation,
    handovers,
  });
  expect(responsibleChoices(person)).toEqual([
    { label: '合成同事', value: '0012' },
  ]);
  expect(original.handovers[0]).not.toBe(handovers[0]);
});

// 经办补核只能由在办关联单授权，历史补核不可沿用。
it('跨日须重核单列在当前关联单，历史已结束单不得提示', async () => {
  const { requiresRecheck } = await import('./detail');
  const link = { active: true, actions: ['RECHECK_EXIT'] };
  expect(requiresRecheck(link)).toBe(true);
  expect(requiresRecheck({ ...link, active: false })).toBe(false);
  expect(requiresRecheck({ active: true, actions: ['WITHDRAW'] })).toBe(false);
});
