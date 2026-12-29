// 对照表不得把技术定位当作姓名或工号。
import { expect, it, vi } from 'vitest';
import { comparison, mergeActions, splitTarget } from '../display';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
// 同一工作由服务端提供名称，前端不回退到内部门店值。
const here = {
  personNo: 'P1',
  fields: { name: '示例甲', staffNo: '0007', company: 'hidden-key' },
  names: { company: '示例公司' },
};
const other = { personNo: 'P2', fields: { name: '示例乙', staffNo: '0008' } };
const context = {
  receipt: {},
  pair: {
    fromNumber: 'P2',
    toNumber: 'P1',
    fromUse: 'PURGED',
    toUse: 'AVAILABLE',
  },
  identity: { fromIdentity: 'expired', toIdentity: '00001' },
};

// 本档始终放在左边，不能显示到期原件或无权手机号。
it('按本档方向展示差异，省略无权项，原号只认受控展示', () => {
  const rows = comparison(here, other, context);
  expect(rows.find((row) => row.key === 'staffNo')).toMatchObject({
    left: '0007',
    right: '0008',
  });
  expect(rows.find((row) => row.key === 'identity')).toMatchObject({
    left: '00001',
    right: 'personnelProfile.missing',
  });
  expect(rows.some((row) => row.key === 'phone')).toBe(false);
  expect(JSON.stringify(rows)).not.toContain('hidden-key');
  expect(JSON.stringify(rows)).not.toContain('expired');
});

// 离职也可核实原档，但按过去日期查看时不开放。
it('只按服务端许可展示合拆，不能从普通修改权推断', () => {
  expect(
    mergeActions({ actions: ['MERGE'], fields: { status: 'EXITED' } }, true),
  ).toEqual(['merge']);
  expect(mergeActions({ actions: ['SPLIT', 'MERGE'] }, false)).toEqual([]);
  expect(mergeActions({ actions: ['requestName'] }, true)).toEqual([]);
  expect(splitTarget({ ...here, splitRevisions: { P2: '01' } })).toEqual({
    personNo: 'P2',
  });
  expect(splitTarget(here)).toBeUndefined();
});
