// 同一份获权资料分到任职、敏感和基本三块，不增不减。
import { expect, it } from 'vitest';

import { detailCards } from '../cards';
import { detailGroups } from '../model';

const fields = {
  'bank.name': '合成银行',
  'identity.kind': 'CN_ID',
  company: 'C1',
  date: '2026-01-02',
  name: '合成上级',
  phone: '+8613900000001',
};
// 证件号、卡号和工资后端只给遮住的一组。
const masked = {
  'bank.number': '5678',
  'identity.number': '0028',
  salary: '',
};
const names = (cells: { label: string }[]) => cells.map((cell) => cell.label);

it('证件、银行卡和工资归敏感资料，公司和日期归任职', () => {
  const row = { fields, masked, names: { company: '合成甲公司' } };
  const groups = detailGroups(row, '未设置');
  const cards = detailCards(groups);
  expect(names(cards.sensitive)).toEqual([
    'identityType',
    'identityNumber',
    'salary',
    'bankName',
    'bankNumber',
  ]);
  expect(names(cards.work)).toEqual(['company', 'date']);
  expect(names(cards.person)).toEqual(['name', 'phone']);
  const before = [...groups.basic, ...groups.pay, ...groups.job];
  const after = [...cards.sensitive, ...cards.work, ...cards.person];
  expect(after).toHaveLength(before.length);
});

// 两家公司任职时工资跟着选中的公司走，仍归敏感资料。
it('两家公司任职时工资也只在敏感资料里出现一次', () => {
  const row = {
    companies: { A: '合成甲公司', B: '合成乙公司' },
    fields: { ...fields, staffNo: '0008' },
    masked,
  };
  const cards = detailCards(detailGroups(row, '未设置'));
  expect(names(cards.sensitive).filter((key) => key === 'salary')).toEqual([
    'salary',
  ]);
  expect(names(cards.work)).toEqual(['staffNo', 'date']);
});

it('没有获权内容时三块都是空的，由页面决定不显示', () => {
  expect(detailCards(detailGroups({}, '未设置'))).toEqual({
    person: [],
    sensitive: [],
    work: [],
  });
});
