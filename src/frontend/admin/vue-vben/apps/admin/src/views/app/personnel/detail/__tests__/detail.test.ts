// 日名册详情只展示当前公司、当前查看日期下的获权资料。
import { expect, it, vi } from 'vitest';

import {
  detailActions,
  detailGroups,
  detailReader,
  salaryText,
} from '../model';

// 整块无权时不得保留标题或无值行。
it('无工资卡证权限时整块移除，姓名与工号保持原值', () => {
  const groups = detailGroups(
    {
      fields: { name: '示例甲', staffNo: '0007', company: 'a' },
      names: { company: '甲公司' },
    },
    '无名称',
  );
  expect(groups.basic).toEqual([
    { label: 'name', value: '示例甲' },
    { label: 'company', value: '甲公司' },
  ]);
  expect(groups.pay).toEqual([]);
  expect(groups.job).toEqual([]);
});

// 多公司时总数和用工条件按公司展示，账户字段只列一次。
it('两个公司切换时分开工号和工资，共用卡号只出现一次', () => {
  const row = {
    fields: { staffNo: '0007' },
    masked: { 'bank.number': '1234', salary: '' },
    companies: { a: '甲', b: '乙' },
  };
  const groups = detailGroups(row, '');
  const card = { label: 'bankNumber', value: '', item: 'bank.number' };
  expect(groups.basic).toContainEqual({ ...card, tail: '1234' });
  expect(groups.pay).toEqual([]);
  expect(groups.job).toContainEqual({ label: 'staffNo', value: '0007' });
  const pay = { label: 'salary', value: '', item: 'salary', tail: '' };
  expect(groups.job).toContainEqual(pay);
  expect(salaryText('9999999999999999.01')).toBe('9,999,999,999,999,999.01');
});

// 页面只认遮住后的那一组，旧接口或错误返回的完整内容也不显示。
it('三类内容只按遮住项显示，混进来的完整内容不显示', () => {
  const row = {
    fields: { 'identity.number': '99000020000229001X', 'bank.number': '0001' },
    salary: '6300.00',
  };
  const text = JSON.stringify(detailGroups(row, ''));
  expect(text).not.toMatch(/9900|0001|6300/);
  const masked = { 'identity.number': '001X' };
  expect(detailGroups({ ...row, masked }, '').basic).toEqual([
    {
      label: 'identityNumber',
      value: '',
      item: 'identity.number',
      tail: '001X',
    },
  ]);
});

// 在职不代表能够办理，历史和离职记录没有入口。
it('历史、离职和未授权只读，试用期到期仍需人工办理', () => {
  const row = {
    actions: ['regularize', 'transfer', 'exit'],
    fields: { status: 'PROBATION' },
  };
  expect(detailActions(row, false)).toEqual([]);
  expect(detailActions({ ...row, fields: { status: '已离职' } }, true)).toEqual(
    [],
  );
  expect(detailActions({ ...row, actions: [] }, true)).toEqual([]);
  expect(detailActions(row, true)).toEqual(['exit', 'move', 'regularize']);
  expect(
    detailActions({ ...row, fields: { status: 'REGULAR' } }, true),
  ).toEqual(['exit', 'move']);
});

// 人为延后第一家公司回包。
function slowRead() {
  let finish!: (row: { key: string }) => void;
  const pending = new Promise<{ key: string }>((resolve) => {
    finish = resolve;
  });
  return { pending, finish };
}

// 旧响应后到也不能覆盖新公司，抽屉关闭后全部清场。
it('切换公司立即清除前一家公司资料和照片，迟到响应无效', async () => {
  const clear = vi.fn();
  const reader = detailReader(clear);
  const { pending, finish } = slowRead();
  const first = reader.load(() => pending);
  await reader.load(async () => ({ key: 'b', photos: ['BANK'] }));
  finish({ key: 'a' });
  await first;
  expect(reader.row.value?.key).toBe('b');
  const next = reader.load(async () => ({ key: 'c' }));
  expect(reader.row.value).toBeUndefined();
  expect(clear).toHaveBeenCalledTimes(3);
  await next;
  expect(reader.row.value?.photos).toBeUndefined();
  reader.clear();
  expect(reader.row.value).toBeUndefined();
});

// 原查询固定在同一快照的第二页。
const query = {
  key: 'k1',
  snapshot: 's',
  day: '2026-12-28',
  page: 2,
  size: 20,
  filters: { store: '09' },
};

// 「查看」沿用打开详情时的定位，返回的不是所选项目时不显示。
it('按原定位一次只看一项，答非所问按没有内容处理', async () => {
  const { revealDaily } = await import('../reveal');
  const RevealDaily = vi.fn(async () => ({ item: 'salary', value: '6300.00' }));
  const reveal = (item: string) => revealDaily({ RevealDaily }, query, item);
  expect(await reveal('salary')).toBe('6300.00');
  expect(RevealDaily).toHaveBeenCalledWith({ target: query, item: 'salary' });
  expect(await reveal('bank.number')).toBe('');
});

// 同名、相同工号均不能代替名册返回的定位。
it('不同公司或失效快照不能显示为所选详情', async () => {
  const { selectedDetail, selectCompany, profileTarget } = await import(
    '../model'
  );
  const item = { key: 'k2', fields: { name: '示例甲' } };
  const next = selectCompany(query, 'k2');
  expect(next).toEqual({ ...query, key: 'k2' });
  expect(selectedDetail(next, { snapshot: 's', items: [item] })).toEqual(item);
  expect(() =>
    selectedDetail(query, { snapshot: 's', items: [item] }),
  ).toThrow();
  expect(() =>
    selectedDetail(next, { snapshot: 'changed', items: [item] }),
  ).toThrow();
  expect(profileTarget(item, 'phone')).toEqual({
    name: 'PersonnelRoster',
    query: { kind: 'phone', key: 'k2' },
  });
});

// 岗位只使用当前授权名称，历史保留各自日期和经办人。
it('岗位按获权字段显示，无日期不推算结束日', async () => {
  const { postColumns, postValue } = await import('../model');
  const post = {
    kind: 'PRIMARY',
    fields: { store: '01', department: '20' },
    names: { store: '示例店' },
  };
  expect(postColumns([post])).toEqual(['kind', 'store', 'department']);
  expect(postColumns([{ ...post, from: '2026-12-28' }])).toEqual([
    'kind',
    'store',
    'department',
    'from',
    'lastDay',
  ]);
  expect(postValue(post, 'department', '未设置')).toBe('未设置');
  expect(postValue(post, 'store', '未设置')).toBe('示例店');
  expect(postValue(post, 'position', '未设置')).toBe('');
});

// 试用期提醒只依据公司日期，既不推进状态也不补造权限。
it('到期提醒由公司当天决定，历史查看不出现提醒', async () => {
  const { probationDue } = await import('../model');
  const row = { fields: { status: 'PROBATION', probationEnd: '2026-12-28' } };
  expect(probationDue(row, '2026-12-27')).toBe(false);
  expect(probationDue(row, '2026-12-28')).toBe(true);
  expect(probationDue(row, undefined)).toBe(false);
  expect(detailActions(row, true)).toEqual([]);
  expect(row.fields.status).toBe('PROBATION');
});

// 合成全部资料动作。
const actionable = {
  actions: [
    'note',
    'changePhone',
    'requestName',
    'requestIdentity',
    'requestCard',
    'MERGE',
    'SPLIT',
  ],
};

// 资料修改和档案合并只能按当前返回的动作逐项展示。
it('允许修改资料或合并时只生成对应入口', async () => {
  const { profileActions } = await import('../model');
  const row = actionable;
  expect(profileActions(row, true)).toEqual([
    'note',
    'phone',
    'identity',
    'card',
    'merge',
    'undoMerge',
  ]);
  expect(profileActions(row, false)).toEqual([]);
  expect(
    profileActions({ ...row, fields: { status: 'EXITED' } }, true),
  ).toEqual([]);
  expect(profileActions({ actions: ['requestName'] }, true)).toEqual([
    'identity',
  ]);
});

// 两种卡证分别被清除或待补。
const fields = {
  'identity.clearedOn': '2026-12-01',
  'bank.missing': 'true',
};
const masked = { 'identity.number': '0001', 'bank.number': '0002' };

// 已清除和待补不重显旧卡号，允许展示预计清除日的资料保留原值。
it('卡证状态分开处理，按返回的业务日提示清除时间', async () => {
  const { documentStatus } = await import('../model');
  expect(documentStatus({ fields }, 'identity')).toEqual({
    label: 'cleared',
    day: '2026-12-01',
  });
  expect(documentStatus({ fields }, 'bank')).toEqual({ label: 'missingCard' });
  expect(
    documentStatus({ fields: { 'identity.dueOn': '2026-12-31' } }, 'identity'),
  ).toEqual({ label: 'clearDate', day: '2026-12-31' });
  expect(detailGroups({ fields, masked }, '').basic).toEqual([]);
  expect(detailGroups({ fields, masked }, '').pay).toEqual([]);
  expect(
    detailGroups({ fields: { 'identity.kind': 'PASSPORT' } }, '').basic,
  ).toContainEqual({ label: 'identityType', value: 'PASSPORT' });
});

// 合成获权原件的定位。
const target = {
  category: 'ID_FRONT',
  assetId: '0001',
  caseId: '0002',
  edition: '09',
};
const row = { photoTargets: [target] };

// 照片只沿用详情签发的位置，不能从姓名、证件或编号猜测。
it('原件读取和展示回执绑定所选公司、快照和版本', async () => {
  const { photoRequests } = await import('../model');
  expect(photoRequests(row, query)).toEqual([
    {
      category: 'ID_FRONT',
      input: {
        daily: query,
        assetId: '0001',
        caseId: '0002',
        edition: '09',
      },
    },
  ]);
});

// 撤销原件入口。
it('已清除或定位不全时不提供原件入口', async () => {
  const { photoRequests } = await import('../model');
  expect(
    photoRequests(
      { ...row, fields: { 'identity.clearedOn': '2026-12-01' } },
      query,
    ),
  ).toEqual([]);
  expect(
    photoRequests({ photoTargets: [{ ...target, edition: '' }] }, query),
  ).toEqual([]);
  expect(photoRequests({}, query)).toEqual([]);
});
