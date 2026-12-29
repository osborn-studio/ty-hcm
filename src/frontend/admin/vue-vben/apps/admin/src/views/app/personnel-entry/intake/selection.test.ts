// 图19、20只信服务器逐行登记去向，全部为合成样例。
import { expect, it } from 'vitest';

import { columnField, confirmBody, issueRows, splitLines } from './selection';

// 行号改变时仍按登记对应的组键判断，不按姓名或顺序判断。
it('重复或换序重传只接受本次可办理的人，保留原登记和提醒', () => {
  const done = { key: '旧', state: 'ACCEPTED', row: 2 };
  const next = { key: '新', state: 'ELIGIBLE', row: 3, shortage: true };
  const first = splitLines([done, next, next]);
  expect(first.ready).toEqual([next]);
  expect(first.accepted).toEqual([done]);
  // 换序后同号已受理，改原单也不能再次开户。
  const again = splitLines([
    { ...next, row: 2, state: 'ACCEPTED' },
    { ...done, row: 3, state: 'ORIGINAL' },
  ]);
  expect(again.ready).toEqual([]);
  expect(again.problems[0]?.row).toBe(3);
});

// 预检和正式确认均按已核实的登记号，未核的不提交。
it('十人中两人不合格可先办八人，未核实名单不可进入确认', () => {
  const lines = Array.from({ length: 10 }, (_, n) => ({
    key: String(n),
    row: n + 2,
    state: n < 8 ? 'ELIGIBLE' : 'VERIFY',
  }));
  const request = {
    requestId: '0001',
    objectId: '002',
    verifiedNewRegistrations: ['0007'],
  };
  expect(confirmBody(request, { snapshot: '现版', lines })).toEqual({
    ...request,
    snapshot: '现版',
    keys: ['0', '1', '2', '3', '4', '5', '6', '7'],
  });
  expect(confirmBody(request, { lines })).toBeUndefined();
});

// 问题清单只消费获准的行列说明，原值和额外字段不参与显示。
it('错误列有位置、原因和改法，不复制证件、工资、手机或原始行', () => {
  const line = {
    row: 9,
    column: 5,
    problem: '没有该门店',
    fix: '按现有名称填写',
    phone: '10000000008',
    identity: '000000000012345678',
    amount: '6000.30',
    value: '任意原值',
  };
  expect(issueRows([line])).toEqual([
    { row: 9, column: 5, problem: '没有该门店', fix: '按现有名称填写' },
  ]);
});

// 问题行同时说明模板中的原始列位置和人事字段。
it('按签认的模板列顺序显示问题项，未知列不猜测个人字段', () => {
  expect(columnField(5)).toBe('store');
  expect(columnField(9)).toBe('salary');
  expect(columnField(13)).toBe('seat');
  expect(columnField(100)).toBeUndefined();
  expect(columnField(0)).toBeUndefined();
});
