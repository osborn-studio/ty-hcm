// 岗位目录只接受同一公司门店与当前选项。
import { expect, it } from 'vitest';

import { directory, original, postName, eligible } from './directory';

// 门店同名时不按名称猜测范围。
it('保留同一门店的公司和办理依据，不显示空名称', () => {
  const stores = directory([
    {
      company: 'c',
      companyName: '甲',
      store: '01',
      storeName: '门店',
      objectId: 'o',
    },
    {
      company: 'd',
      companyName: '乙',
      store: '01',
      storeName: '门店',
      objectId: 'o2',
    },
    { store: '02' },
  ]);
  expect(stores.forCompany('c')).toEqual([
    { label: '门店', value: '01', objectId: 'o' },
  ]);
  expect(stores.companies).toHaveLength(2);
});

// 只有当前门店真实有效、名称完整的岗位可选。
it('部门与岗位受目标门店限制，不能用业务键代替名称', () => {
  const post = {
    store: '1',
    position: 'p',
    positionName: '主管',
    department: 'd',
    departmentName: '前厅',
  };
  expect(
    eligible(
      [post, { ...post, store: '2' }, { ...post, positionName: undefined }],
      '1',
    ),
  ).toEqual([post]);
  expect(postName({ names: { store: '门店', position: '主管' } })).toBe(
    '门店 · 主管',
  );
});

// 试用与支援的只读内容不夹带工资。
it('只展示相应类型的获准原值', () => {
  const row = {
    salary: '5.00',
    names: { company: '甲公司', position: '主管', payGroup: '小时工' },
    fields: { probationEnd: '2026-12-31' },
  };
  expect(original(row, 'PROBATION')).toEqual({ probationEnd: '2026-12-31' });
  expect(original(row, 'SECONDMENT')).toEqual({ position: '主管' });
  expect(original(row, 'TRANSFER')).toEqual(row.names);
});
