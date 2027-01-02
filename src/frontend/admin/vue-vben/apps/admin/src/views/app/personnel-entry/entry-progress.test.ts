// 入职详情的步骤、缺项和主按钮，全部来自单据现有的阶段和动作。
import { expect, it, vi } from 'vitest';

import {
  checklist,
  entryPosition,
  entrySteps,
  missingItems,
  splitActions,
} from './entry-progress';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: Record<string, string>) =>
    values ? `${key}:${Object.values(values).join('|')}` : key,
}));

// 每个阶段只对应一步，办完的单子六步都完成。
it.each([
  ['DRAFT', 0],
  ['FILL', 1],
  ['SUPPLEMENT', 1],
  ['VERIFY', 2],
  ['RETURNED', 2],
  ['PENDING', 3],
  ['BLOCKED', 3],
  ['ARRIVAL', 4],
  ['DATE_FAILED', 4],
  ['FAILED', 5],
  ['APPLIED', 6],
])('阶段 %s 停在第 %i 步', (stage, position) => {
  expect(entryPosition(stage)).toBe(position);
});

// 详情没读到时先按清单的页签，认不出来就不猜。
it('没有阶段时按页签，取消和不认识的都不给步骤', () => {
  expect(entryPosition(undefined, '审批中')).toBe(3);
  expect(entryPosition('CANCELLED', '已取消')).toBeUndefined();
  expect(entryPosition('', '没见过')).toBeUndefined();
});

// 办完的写谁哪天办的，同一动作办过几次取最后一次。
it('步骤写明办理人、当前等谁和到岗日期', () => {
  const steps = entrySteps(2, {
    day: '2027-02-01',
    records: [
      { action: '发起入职', actor: '甲', at: '2027-01-03 09:00' },
      { action: '提交资料', actor: '乙', at: '2027-01-04 09:00' },
      { action: '提交资料', actor: '乙', at: '2027-01-05 09:00' },
    ],
    waiting: '等 HR',
  });
  expect(steps.map((step) => step.state)).toEqual([
    'done',
    'done',
    'now',
    'wait',
    'wait',
    'wait',
  ]);
  expect(steps[0]?.note).toBe('osEntry.detail.by:2027-01-03|甲');
  expect(steps[1]?.note).toBe('osEntry.detail.by:2027-01-05|乙');
  expect(steps[2]?.note).toBe('等 HR');
  expect(steps[4]?.note).toBe('2027-02-01');
});

// 没有记录就不写，不编日期和人名。
it('没有记录的步骤不写说明，办完后没有当前步骤', () => {
  const steps = entrySteps(6, { records: [] });
  expect(steps.every((step) => step.state === 'done')).toBe(true);
  expect(steps[0]?.note).toBeUndefined();
});

// 原因里也会有顿号和逗号，不能拆成两项。
it('缺项只认约定的名称，原因原样保留', () => {
  expect(
    missingItems(
      '核验资料，待补：证件号码（不一致、请核对，重填）、手机号，证件姓名不一致',
    ),
  ).toEqual([
    { key: 'identity.number', reason: '不一致、请核对，重填' },
    { key: 'phone', reason: '' },
  ]);
  expect(missingItems('填写资料')).toEqual([]);
  expect(missingItems('待发起，待补：没见过的')).toEqual([]);
  expect(missingItems()).toEqual([]);
});

// 填写中不知道哪些已经填好，只列缺的。
it('本人还在填时只列缺的，不写已交', () => {
  const rows = checklist(1, [{ key: 'bank.number', reason: '' }]);
  expect(rows).toEqual([
    { key: 'bank', missing: [{ key: 'bank.number', reason: '' }] },
  ]);
});

// 交件时四组必填都齐，之后只有退回的才算缺。
it('交件后四组都写已交，要补的单独标出', () => {
  const rows = checklist(2, [{ key: 'registration', reason: '没签字' }]);
  expect(rows.map((row) => [row.key, row.missing.length])).toEqual([
    ['personal', 0],
    ['contact', 0],
    ['bank', 0],
    ['photo', 0],
    ['registration', 1],
  ]);
});

// 服务端按内部名称排序，页面按填写的先后。
it('同一组的缺项按填写顺序排', () => {
  const missing = ['identity.kind', 'identity.number', 'name'].map((key) => ({
    key,
    reason: '',
  }));
  expect(checklist(1, missing)[0]?.missing.map((item) => item.key)).toEqual([
    'name',
    'identity.kind',
    'identity.number',
  ]);
});

// 取消的单子不知道交过什么。
it('取消的单子不列清单', () => {
  expect(checklist(undefined, [])).toEqual([]);
});

// 一页只有一个主按钮，核验页的几个入口只留一个。
it('主按钮是当前该做的一步，其余为普通按钮', () => {
  expect(
    splitActions(['VERIFY', 'RETURN_FIELDS', 'EDIT_JOB', 'SUBMIT', 'CANCEL']),
  ).toEqual({ others: ['EDIT_JOB', 'CANCEL'], primary: 'VERIFY' });
  expect(splitActions(['CHANGE_PLAN', 'ARRIVED', 'VIEW'])).toEqual({
    others: ['CHANGE_PLAN'],
    primary: 'ARRIVED',
  });
});

// 等员工填写时 HR 没有该做的一步，不把改安排冒充成主按钮。
it('轮到别人时没有主按钮', () => {
  expect(splitActions(['EDIT_JOB', 'BY_HR', 'CANCEL'])).toEqual({
    others: ['EDIT_JOB', 'BY_HR', 'CANCEL'],
    primary: undefined,
  });
});
