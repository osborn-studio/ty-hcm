// 只输出获准的检查结论，不把检查载荷、内部号码拼进提示。
import { expect, it, vi } from 'vitest';

import zh from '../../../../../locales/langs/zh-CN/personnel-verify.json';
import {
  approvalTarget,
  arrangement,
  duplicate,
  preflight,
  staff,
  vacancy,
} from '../checks';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

it.each([
  ['沿用', 'staffKeep', true],
  ['可申请', 'staffApply', true],
  ['暂无余量', 'staffFull', false],
  ['待核实', 'staffCheck', false],
  ['已用尽', 'staffUsed', false],
] as const)('工号提示 %s 不泄露预计号', (result, word, ready) => {
  const hint = staff(result);
  expect(hint).toEqual({ word, ready });
  expect(zh[word]).not.toMatch(/\d|预计|预测/);
  expect(zh[word]).toContain(result);
});

it('工号未有可信结论，不能当作有余量', () => {
  expect(staff('未知 000001')).toBeUndefined();
});

it('对方不可见时只保留转办指引，不出现姓名、门店、人数', () => {
  const raw = {
    kind: 'restricted' as const,
    name: '虚构乙',
    store: '虚构二店',
    count: 15,
    position: '虚构岗位',
  };
  const result = duplicate(raw);
  expect(result).toEqual({ word: 'contact', details: [] });
  expect(zh.contact).toBe('请联系有权限的 HR 办理');
  expect(JSON.stringify(result)).not.toMatch(/虚构|15/);
});

it('同名由另一位 HR 核实，仅可信且可见的匹配提供已有档案摘要', () => {
  expect(duplicate({ kind: 'name', name: '虚构乙' })).toEqual({
    word: 'sameName',
    details: [],
  });
  expect(
    duplicate({
      kind: 'former',
      name: '虚构乙',
      store: '虚构店',
      position: '岗位一',
    }),
  ).toEqual({ word: 'rehire', details: ['虚构乙', '虚构店', '岗位一'] });
  expect(duplicate({ kind: 'active' }).word).toBe('reuse');
  expect(duplicate({ kind: 'sameCompany' }).word).toBe('transfer');
  expect(duplicate({ kind: 'failure' }).word).toBe('checkAgain');
});

it('没有编制写明门店、岗位，保留核验结果', () => {
  const names = { store: '虚构甲店', position: '虚构岗位' };
  const items = [{ item: 'name', state: 'PASSED' }];
  const original = { names, items };
  expect(vacancy(original.names, '0')).toEqual({
    word: 'noVacancy',
    place: '虚构甲店 · 虚构岗位',
    count: '0',
  });
  expect(zh.noVacancy).toContain('核验结果已保存');
  expect(items[0]?.state).toBe('PASSED');
  expect(vacancy({}, undefined)).toBeUndefined();
});

it('安排不显示内部编号，金额不做小数运算，无权项整行消失', () => {
  const rows = arrangement({
    names: { store: '虚构甲店', position: '岗位甲' },
    arrangement: {
      store: '10000',
      company: '0007',
      date: '2026-12-30',
      salary: '001200.00',
      currency: 'CNY',
      unit: 'MONTH',
    },
  });
  expect(rows).toContainEqual({ key: 'place', value: '虚构甲店 · 岗位甲' });
  // 后端给的是单位代号，页面按名称显示，不把代号露出来。
  const unit = 'personnelDetail.yuan/personnelDetail.month';
  expect(rows).toContainEqual({ key: 'salary', value: `001200.00 ${unit}` });
  expect(JSON.stringify(rows)).not.toMatch(/10000|0007|company|supervisor/);
});

// 送审后改用办理详情读取，工资只有遮住的一项，不能整行消失。
it('工资遮住时保留这一行和单位，没有权限时不出现', () => {
  const terms = { currency: 'CNY', unit: 'MONTH' };
  const view = { arrangement: terms, masked: { salary: '' } };
  const unit = 'personnelDetail.yuan/personnelDetail.month';
  expect(arrangement(view)).toEqual([
    { key: 'salary', value: '', item: 'salary', unit },
  ]);
  expect(arrangement({ ...view, masked: {} })).toEqual([]);
});

it.each([
  ['沿用原工号', 'staffKeep'],
  ['可申请新工号', 'staffApply'],
  ['暂时没有余量', 'staffFull'],
  ['五位工号已用尽', 'staffUsed'],
  ['工号待核实', 'staffCheck'],
])('核验接口工号结论 %s 采用固定文案', (numberStatus, word) => {
  expect(preflight({ numberStatus }).number?.word).toBe(word);
});

it('预检返回编制和审批人阻碍即使全部通过也不能送审', () => {
  const input = {
    positionFree: 0,
    actions: ['SUBMIT'],
    blockers: ['APPROVER', 'CAPACITY'],
    names: { store: '虚构一店', position: '虚构岗位' },
  };
  expect(preflight(input)).toMatchObject({
    blocked: true,
    capacity: { word: 'noVacancy', place: '虚构一店 · 虚构岗位' },
    issues: ['noApprover'],
  });
});
it('未知或矛盾身份不向当前人暴露任何候选信息', () => {
  expect(
    preflight({ duplicate: 'CONTACT', duplicateActions: ['TAKEOVER'] }).match,
  ).toEqual({ word: 'contact', details: [] });
  expect(preflight({ duplicate: 'CONFLICT' }).match).toEqual({
    word: 'contact',
    details: [],
  });
  expect(preflight({ duplicate: 'WAIT' }).match?.word).toBe('sameName');
});

it('送审和撤回仅按核定修订、版本、代次和动作，不能使用资料版替代', () => {
  const target = {
    caseId: '099',
    revisionId: '09',
    version: '77',
    fillEpoch: '88',
  };
  const input = {
    target,
    revisionNo: '03',
    expectedVersion: '99',
    generation: 5,
    actions: ['WITHDRAW'],
  };
  expect(approvalTarget(input, 'WITHDRAW')).toEqual({
    caseId: '099',
    revisionNo: '03',
    expectedVersion: '99',
    generation: 5,
    action: 'WITHDRAW',
  });
  expect(approvalTarget(input, 'SUBMIT')).toBeUndefined();
  expect(
    approvalTarget({ ...input, expectedVersion: undefined }, 'WITHDRAW'),
  ).toBeUndefined();
});

// 保存前的待核项与审批人授权是两个独立条件。
it('后端给出待核项和核验动作时提示先保存，不能推断缺少审批人', () => {
  const item = {
    state: 'PENDING',
    decidedAt: undefined,
    explanation: undefined,
    generation: 1,
    item: 'name',
    manual: true,
    recognitionHint: undefined,
    verdict: undefined,
  };
  const items = [item];
  expect(preflight({ actions: ['VERIFY'], items })).toMatchObject({
    saveFirst: true,
    issues: [],
  });
  expect(
    preflight({ actions: ['VERIFY'], items, blockers: ['APPROVER'] }),
  ).toMatchObject({ issues: ['noApprover'] });
  expect(
    preflight({ actions: ['SUBMIT'], items: [{ ...item, state: 'PASSED' }] })
      .saveFirst,
  ).toBe(false);
  expect(preflight({ items, actions: [] }).saveFirst).toBe(false);
});

// P57 由预检明示缺上级，不能把无权读取上级姓名当作未设置。
it('导入待选上级由阻断项提示，不能只给内容已更新', () => {
  expect(preflight({ blockers: ['SUPERVISOR', 'APPROVER'] })).toMatchObject({
    blocked: true,
    issues: ['noSupervisor', 'noApprover'],
  });
  expect(preflight({ names: {}, blockers: [] }).issues).not.toContain(
    'noSupervisor',
  );
});
