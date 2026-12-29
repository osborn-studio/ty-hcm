// 只输出获准的检查结论，不把检查载荷、内部号码拼进提示。
import { expect, it, vi } from 'vitest';

import zh from '../../../../../locales/langs/zh-CN/personnel-verify.json';
import { arrangement, duplicate, staff, vacancy } from '../checks';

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
      unit: '元/月',
    },
  });
  expect(rows).toContainEqual({ key: 'place', value: '虚构甲店 · 岗位甲' });
  expect(rows).toContainEqual({ key: 'salary', value: '001200.00 元/月' });
  expect(JSON.stringify(rows)).not.toMatch(/10000|0007|company|supervisor/);
});
