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

// 待补证只从当前详情返回的原申请继续，不能拿别人的草稿。
const original = {
  kind: 'MERGE',
  caseId: '07',
  revisionNo: '02',
  revisionId: '08',
  version: '1',
  fromNumber: 'P1',
  toNumber: 'P2',
};

it('从待补证原稿恢复合并方向，过滤错人、错事项和不完整修订', async () => {
  const { drafts } = await import('../display');
  const recordDrafts = [
    original,
    { ...original, fromNumber: 'P3' },
    { ...original, kind: 'SPLIT' },
    { ...original, version: '' },
  ];
  const list = drafts({ ...here, recordDrafts }, false);
  expect(list).toHaveLength(1);
  expect(list[0]).toMatchObject({
    mode: 'keepOther',
    receipt: original,
    other: { personNo: 'P2' },
  });
});

// 两家公司按后台标识比对，显示时必须转成获权名称。
it('同公司在职和已合并阻止开单，公司名称不能用后台值替代', async () => {
  const { precheck, companyName } = await import('../display');
  const active = { ...here, fields: { ...here.fields, status: 'REGULAR' } };
  const second = {
    ...other,
    fields: { ...other.fields, status: 'ACTIVE', company: 'hidden-key' },
  };
  expect(precheck(active, second)).toBe('sameCompany');
  expect(precheck({ ...here, splitRevisions: { P3: '01' } }, other)).toBe(
    'merged',
  );
  expect(precheck(here, other)).toBeUndefined();
  expect(companyName('hidden-key', here, other)).toBe('示例公司');
  expect(companyName('no-key', here, other)).toBeUndefined();
});
