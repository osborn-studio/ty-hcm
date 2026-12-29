// 同名核对的左右栏独立取本次授权的内容。
import { expect, it } from 'vitest';

import { nameColumns } from '../reviews';

// 证件号无精度转换，不回填另一侧。
it('新员工和已有档案分列使用自己的姓名和证件', () => {
  expect(
    nameColumns({
      subjectFields: { name: '合成甲', 'identity.number': '00001' },
      candidateFields: { name: '合成乙', 'identity.number': '00002' },
    }),
  ).toEqual([
    {
      title: 'newEmployee',
      values: { employeeName: '合成甲', documentNo: '00001' },
    },
    {
      title: 'candidate',
      values: { employeeName: '合成乙', documentNo: '00002' },
    },
  ]);
});

// 没有资料的一侧不从候选人列表取姓名，也不留空标题。
it('缺栏或只返回无关字段时不显示', () => {
  expect(nameColumns({ candidateFields: { 'bank.number': '禁用' } })).toEqual(
    [],
  );
  expect(
    nameColumns({
      subjectFields: { name: '' },
      candidateFields: { name: '合成乙' },
    }),
  ).toEqual([{ title: 'candidate', values: { employeeName: '合成乙' } }]);
});
