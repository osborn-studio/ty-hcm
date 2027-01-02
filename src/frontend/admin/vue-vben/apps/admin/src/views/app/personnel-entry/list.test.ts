import { expect, it } from 'vitest';

// 入职清单只展示接口提供的计数、字段和办理入口。
import {
  entryActions,
  entryFilters,
  entryTabs,
  pageRequest,
  returnNotes,
  visibleFields,
} from './list';

// 全部与七个分组的计数不从当前页汇总。
it('审批退回和代录都计入后端给出的等 HR 核验数', () => {
  const counts = { 全部: '45', '等 HR 核验': '22', 待到岗: '4' };
  const tabs = entryTabs(counts);
  expect(tabs.map((tab) => tab.key)).toEqual([
    '全部',
    '待发起',
    '等员工',
    '等 HR 核验',
    '审批中',
    '待到岗',
    '已入职',
    '已取消',
  ]);
  expect(tabs[3]?.count).toBe('22');
});

// 只使用原样返回的等候人和日期，不将选择器状态混入查询。
it('查询保留门店前导零和公司当地日期，翻页携带原快照', () => {
  const filters = entryFilters({
    keyword: ' 小乔 ',
    companyKey: '甲',
    storeId: '001',
    waiting: '经办 HR',
    dates: ['2026-12-29', '2027-01-02'],
    ignored: 1,
  });
  expect(filters).toEqual({
    keyword: '小乔',
    companyKey: '甲',
    storeId: '001',
    waiting: '经办 HR',
    from: '2026-12-29',
    to: '2027-01-02',
  });
  expect(
    pageRequest(filters, '全部', { page: 1, pageSize: 20 }, '旧'),
  ).toStrictEqual({
    ...filters,
    page: 1,
    pageSize: 20,
  });
  expect(
    pageRequest(filters, '待到岗', { page: 2, pageSize: 20 }, '原'),
  ).toMatchObject({
    tab: '待到岗',
    snapshot: '原',
  });
});

// 无权字段不保留空标题，返回空值和不返回是两回事。
it('只显示获权列并合并门店与岗位', () => {
  expect(
    visibleFields([
      { storeName: '甲店', progress: '待发起', actions: ['EDIT'] },
    ]),
  ).toEqual(['position', 'progress', 'actions']);
  expect(visibleFields([])).toEqual([]);
});

// 接手跨进度展示，不能按状态猜测权限。
it.each(['待发起', '待填写', '待补交', '待核验', '审批退回', '待到岗'])(
  '%s 按原操作展示接手',
  (progress) => {
    expect(entryActions({ progress, actions: ['VIEW', 'TAKE_OVER'] })).toEqual([
      'VIEW',
      'TAKE_OVER',
    ]);
    expect(entryActions({ progress })).toEqual([]);
  },
);

// 查验和计划改期各有独立入口，受阻单不得推断为未到岗。
it('合并查验入口，保留申请改期和日期受阻处理', () => {
  expect(
    entryActions({
      actions: ['ARRIVED', 'MISMATCH', 'NO_SHOW', 'CHANGE_PLAN'],
    }),
  ).toEqual(['ARRIVED', 'CHANGE_PLAN']);
  expect(
    entryActions({
      progress: '已报到，实际日期受阻',
      actions: ['VIEW', 'VERIFY_DATE'],
    }),
  ).toEqual(['VIEW', 'VERIFY_DATE']);
  expect(
    entryActions({
      progress: '正在核对结果',
      actions: ['VIEW', 'EDIT_JOB', 'CANCEL'],
    }),
  ).toEqual(['VIEW']);
});

// 查看时不将不可见资料或未知动作拼进按钮。
it('未知操作不会显示，代录纠错与重开按接口开放', () => {
  expect(
    entryActions({
      actions: ['EDIT_PROXY', 'WITNESS', 'REFILL', 'OTHER_ACTION'],
    }),
  ).toEqual(['EDIT_PROXY', 'WITNESS', 'REFILL']);
});

// 原因只取可见文字，不显示字段键或空标题。
it('入职详情逐行保留退回原因并去重，缺省不展示', () => {
  expect(returnNotes()).toEqual([]);
  expect(
    returnNotes({
      'bank.number': '照片不清晰\n请重填',
      name: '请重填',
      'identity.kind': '',
    }),
  ).toEqual(['照片不清晰', '请重填']);
});

// 只展示本次授权的清除日期，不见空标题、未知技术字段或原始号码。
it('经办详情按字段显示清除状态', async () => {
  const { clearedFields } = await import('./list');
  expect(
    clearedFields({
      'identity.photo': '已清除 2027-01-31',
      'bank.number': '已清除 2027-01-31',
      other: '忽略',
    }),
  ).toEqual([
    { field: 'identity.photo', value: '已清除 2027-01-31' },
    { field: 'bank.number', value: '已清除 2027-01-31' },
  ]);
  expect(clearedFields()).toEqual([]);
});

// P81 未到期原件从详情读取，不借用核验或名册的读件资格。
it('取消单只使用当前详情的证卡和版本定位', async () => {
  const { retainedEntry } = await import('./list');
  const values = {
    'identity.kind': 'PASSPORT',
    'bank.name': '合成银行',
    unknown: '不可见',
  };
  const file = {
    sequence: 1,
    assetId: '007',
    edition: '002',
    category: 'BANK_CARD',
  };
  const card = retainedEntry(
    { values, originals: [file, { ...file, category: 'OTHER' }] },
    '01',
  );
  expect(card.fields).toEqual([
    { field: 'identity.kind', value: 'PASSPORT' },
    { field: 'bank.name', value: '合成银行' },
  ]);
  expect(card.photos).toEqual([
    {
      category: 'BANK_CARD',
      target: { caseId: '01', assetId: '007', edition: '002' },
    },
  ]);
  expect(retainedEntry({ originals: [file] }).photos).toEqual([]);
});

// 清除后即使旧组件曾得到数据，也不能拿旧值、残缺版本或其他原件补位。
it('到期按字段移除原文和原件', async () => {
  const { retainedEntry } = await import('./list');
  const masked = { 'identity.number': '0001', 'bank.number': '0002' };
  const values = { 'identity.number': '虚构', 'bank.number': '虚构' };
  const cleared = {
    'identity.number': '已清除 2027-01-31',
    'bank.number': '已清除 2027-01-31',
    'identity.photo': '已清除 2027-01-31',
  };
  const originals = [
    { sequence: 1, assetId: '01', edition: '02', category: 'ID_FRONT' },
    { sequence: 1, edition: undefined, assetId: '02', category: 'BANK_CARD' },
  ];
  const row = { values, masked, cleared, originals };
  expect(retainedEntry(row, '01')).toEqual({ fields: [], photos: [] });
  expect(retainedEntry({})).toEqual({ fields: [], photos: [] });
});

// 两个号码只认遮住的一组，混进来的完整号码不显示。
it('取消单的证件号和卡号只带后四位', async () => {
  const { retainedEntry } = await import('./list');
  const values = { 'identity.number': 'FULL0001', 'bank.name': '合成银行' };
  const masked = { 'bank.number': '5678' };
  expect(retainedEntry({ values, masked }, '01').fields).toEqual([
    { field: 'bank.name', value: '合成银行' },
    { field: 'bank.number', value: '', tail: '5678', item: 'bank.number' },
  ]);
});
