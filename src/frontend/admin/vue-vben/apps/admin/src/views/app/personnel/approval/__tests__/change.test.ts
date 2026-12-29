// 前后对照、接收范围和当前审批资格。
import { expect, it } from 'vitest';

import {
  changes,
  currentTicket,
  employeeFields,
  revisionKeys,
} from '../comparison';
import { commands, storeChoices } from '../desk';
import { panelFor, receiptFound, returnImpact } from '../registry';

// 接收读取限定四项，即使混入其他字段也不展示。
it('确认接收只看姓名工号日期岗位', () => {
  const data = {
    name: '甲',
    staffNo: '003',
    position: '厨师',
    date: '2027-01-02',
    salary: '3000',
    phone: '000',
  };
  expect(employeeFields(data)).toEqual({
    employeeName: '甲',
    staffNo: '003',
    position: '厨师',
    effectiveOn: '2027-01-02',
  });
});

// 调薪前后分别取单位，审批资格以最新对照为准。
it('换工资单位呈现两侧金额且失权后不可批准', () => {
  const pay = {
    before: '9007199254740993.10',
    currency: '元',
    unit: '月',
    after: '85.20',
    afterUnit: '小时',
    afterCurrency: '元',
  };
  expect(changes({ payComparison: true }, pay)).toContainEqual({
    key: 'salary',
    before: '9007199254740993.10 元/月',
    after: '85.20 元/小时',
  });
  const row = currentTicket(
    { actions: ['APPROVE', 'RETURN'] },
    { actions: ['RETURN'], generation: 8 },
  );
  expect(row.generation).toBe(8);
  expect(commands('pending', row, true)).toEqual(['RETURN']);
});

// 与原安排不同和与上次不同分别显示，禁止透传未知字段。
it('标记重新提交差异，不展示隐藏的字段', () => {
  const detail = {
    changedFields: ['company', 'store', 'bank'],
    before: { company: '合成公司', store: '甲店' },
    after: { store: '乙店', bank: '禁用' },
  };
  expect(revisionKeys(detail)).toEqual(['company', 'store']);
  expect(JSON.stringify(changes(detail))).not.toContain('禁用');
});

// 原安排保留且不将拟恢复当作已复职。
it('离职取消不推断新的末日，改名只比对获权字段', () => {
  expect(changes({ before: { lastDay: '2027-01-01' } })).toContainEqual({
    key: 'lastDay',
    before: '2027-01-01',
    after: undefined,
  });
  expect(changes({ after: { 'identity.number': '001' } })).toContainEqual({
    key: 'documentNo',
    before: undefined,
    after: '001',
  });
});

// 门店标识和显示名分开，所有变动复用同一面板。
it('按登记表接入变动审批', () => {
  expect(storeChoices({ '007': '甲店' })).toEqual([
    { value: '007', label: '甲店' },
  ]);
  for (const kind of ['MOVE', 'EXIT', 'ENTRY_DATE', 'IDENTITY', 'RESOLUTION']) {
    expect(panelFor('pending', { kind })).toBeDefined();
  }
});

// 图 26 退回单据不能沿用档案合并对照的标题。
it('退回影响区分首次入职和其他单据', () => {
  expect(returnImpact({ kind: 'ENTRY' })).toBe('entryReturnImpact');
  expect(returnImpact({ title: '员工入职' })).toBe('entryReturnImpact');
  for (const kind of ['ENTRY_DATE', 'MOVE', 'EXIT', 'RESOLUTION']) {
    expect(returnImpact({ kind })).toBe('returnImpact');
  }
});

// 同意只是核准，不代表合拆生效。
it('执行结果不明须核对同一修订的实际生效状态', () => {
  const row = {
    caseId: '3',
    revision: 1,
    handled: true,
    decision: '同意',
    execution: 'READY',
  };
  expect(receiptFound(row, 'DISPATCH', [row])).toBe(false);
  expect(
    receiptFound(row, 'DISPATCH', [{ ...row, execution: 'APPLIED' }]),
  ).toBe(true);
  expect(
    receiptFound(row, 'DISPATCH', [
      { ...row, revision: 2, execution: 'APPLIED' },
    ]),
  ).toBe(false);
});
