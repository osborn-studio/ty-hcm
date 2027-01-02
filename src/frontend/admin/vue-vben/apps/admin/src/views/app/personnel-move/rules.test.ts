// 图42至44按公司自然日核对，并保留工资原文。
import { expect, it } from 'vitest';

import {
  amountFor,
  datesFor,
  overlaps,
  payRule,
  problems,
  supportConflict,
} from './rules';

// 仅切换工资组不编辑金额，换计发单位或币种必须填写。
const before = {
  masked: { salary: '' },
  salaryUnit: 'HOUR',
  currency: 'CNY',
  actions: ['pay_change'],
};
it('换组同口径沿用原金额且不重传', () => {
  const pay = payRule('TRANSFER', before, { unit: 'HOUR', currency: 'CNY' });
  expect(pay.required).toBe(false);
  expect(amountFor(pay, '99')).toEqual({});
});

// 保持前导零，不做浮点运算。
it.each([
  { unit: 'MONTH', currency: 'CNY' },
  { unit: 'HOUR', currency: 'USD' },
])('单位或币种变更必须提交新金额 %o', (group) => {
  const pay = payRule('RELATION', before, group);
  expect(pay.required).toBe(true);
  for (const invalid of ['', '0.00', '1e3', '1.234', '-7'])
    expect(() => amountFor(pay, invalid)).toThrow();
  expect(amountFor(pay, '0001.01')).toEqual({ amount: '0001.01' });
});

// 不因看得到原工资展示调薪输入。
it('无调薪动作不显示前后金额且禁止夹带', () => {
  const pay = payRule('PAY', { ...before, actions: ['transfer'] });
  expect(pay.visible).toBe(false);
  expect(pay.before).toBeUndefined();
  expect(() => amountFor(pay, '19')).toThrow();
  expect(amountFor(payRule('PAY', before), '27.60')).toEqual({
    amount: '27.60',
  });
});

// 能不能填新工资只看有没有工资这一项，不需要先看到原金额。
it('工资遮住也能调薪，没有这一项权限时不能', () => {
  const pay = payRule('PAY', before);
  expect(pay).toEqual({ required: true, visible: true, before: undefined });
  const denied = payRule('PAY', { ...before, masked: {} });
  expect(denied.visible).toBe(false);
  expect(() => amountFor(denied, '19')).toThrow();
  // 草稿再编辑另行读取前后工资，有权时照旧显示原文。
  const resumed = payRule('PAY', { ...before, salary: '010.20' });
  expect(resumed).toMatchObject({ visible: true, before: '010.20' });
});

// 原末日只读，选定末日不得早于公司当天或超过工作止日。
const period = { from: '2026-12-01', lastDay: '2026-12-26' };
it('已有止日只能提前，无止日可选今天', () => {
  const day = '2026-12-23';
  expect(datesFor(period, '2026-12-26', day)).toBe('sameEnd');
  expect(datesFor(period, '2026-12-27', day)).toBe('earlier');
  expect(datesFor(period, '2026-12-22', day)).toBe('tooEarly');
  expect(datesFor(period, day, day)).toBeUndefined();
  expect(datesFor({}, day, day)).toBeUndefined();
  expect(datesFor({}, '2026-12-29', day, '2026-12-28')).toBe('pastJob');
});

// 支援跨期时换派出岗、工资组、类型被拦，仅调金额不拦。
it('支援期间提示先结束支援，含原最后一天', () => {
  const posts = [{ ...period, kind: 'SECONDMENT' }];
  for (const kind of ['RELATION', 'GRADE', 'TRANSFER'] as const)
    expect(supportConflict(posts, kind, period.lastDay)).toEqual(posts[0]);
  expect(supportConflict(posts, 'TRANSFER', '2026-12-27')).toBeUndefined();
  expect(supportConflict(posts, 'PAY', '2026-12-23')).toBeUndefined();
});

// 追溯转全职保留主兼岗真实交集。
it('逐岗列出劳务转全职需补的期间，任一天有缺额都拦截', () => {
  const posts = [
    { kind: 'PRIMARY', from: '2026-01-01' },
    { kind: 'PART_TIME', from: '2026-12-24' },
    { kind: 'PART_TIME', lastDay: '2026-12-23' },
    { kind: 'PART_TIME', lastDay: '2026-12-22' },
    { kind: 'SECONDMENT' },
  ];
  expect(overlaps(posts, '2026-12-23').map((p) => [p.first, p.last])).toEqual([
    ['2026-12-23', undefined],
    ['2026-12-24', undefined],
    ['2026-12-23', '2026-12-23'],
  ]);
});
// 单行不足就不能提交。
it('解释不足的具体日期和数量', () => {
  const short = {
    position: '备餐',
    first: '2026-12-25',
    last: '2026-12-26',
    shortage: 1,
  };
  const checks = problems({ posts: [{ shortage: 0 }, short] });
  expect(checks.shortages).toEqual([short]);
  expect(checks.blocked).toBe(true);
  expect(problems({ posts: [{ shortage: 0 }] }).blocked).toBe(false);
});

// 不把锁期、原号待核、在办冲突解释为可执行。
it('锁期与在办冲突不能提交', () => {
  expect(problems({ lockCheck: '锁定期冲突' }).blocked).toBe(true);
  expect(problems({ conflicts: ['调入门店在办单'] }).blocked).toBe(true);
  expect(problems({ numberCheck: '工号待核' }).blocked).toBe(true);
});
