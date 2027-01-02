// 单据登记规则与列表投影。
import { expect, it, vi } from 'vitest';

import en from '../../../../../locales/langs/en-US/personnelDesk.json';
import zh from '../../../../../locales/langs/zh-CN/personnelDesk.json';
import {
  amount,
  columnsFor,
  panelFor,
  receiptFound,
  specificMatter,
  workFields,
} from '../registry';

// 三个列表同用登记表，未登记单据不能误开入职。
it('只在我的待办加载审批面板，卡住的单据独立处理', () => {
  const row = { title: '员工入职', actions: ['APPROVE'] };
  expect(panelFor('pending', row)?.key).toBe('ENTRY');
  expect(panelFor('handled', row)).toBeUndefined();
  expect(panelFor('pending', { title: '未知' })).toBeUndefined();
  expect(panelFor('pending', { kind: 'BLOCKED' })).toBeUndefined();
});

// 缺失列随当前结果消失。
it('三个菜单各自只展示获准列', () => {
  const rows = [
    {
      title: '员工入职',
      employeeName: '合成甲',
      decision: '同意',
      waiting: '等核验',
      requiredAction: '审批',
    },
  ];
  expect(columnsFor('handled', rows)).toEqual([
    'title',
    'employeeName',
    'decision',
    'actions',
  ]);
  expect(columnsFor('mine', rows)).toEqual([
    'title',
    'employeeName',
    'waiting',
    'actions',
  ]);
  expect(columnsFor('pending', rows)).toEqual([
    'title',
    'employeeName',
    'requiredAction',
    'actions',
  ]);
});

// 拆回生效后没有等待人，核对工资卡的提醒仍要在列表上看得到。
it('只有说明没有等待人时，仍显示等待列', () => {
  const row = { title: '撤销误合并', situation: '请核对两边的工资卡' };
  expect(columnsFor('mine', [row])).toEqual(['title', 'waiting', 'actions']);
  expect(columnsFor('mine', [{ title: '撤销误合并' }])).toEqual([
    'title',
    'actions',
  ]);
});

// 不把编码、银行卡信息作为用户资料。
it('用工安排只用授权名称和文字金额', () => {
  expect(
    workFields({
      arrangement: {
        store: '007',
        company: '001',
        salary: '8888.01',
        unit: '月',
        currency: '元',
      },
      names: { company: '合成公司' },
    }),
  ).toEqual({ company: '合成公司', salary: '8888.01 元/月' });
});

// 不能用其他人办理或新版本的结果代替本次提交。
it('未知结果必须核实本人办理的同一单据和修订', () => {
  const row = { caseId: '002', revision: 2, generation: 3, step: 1 };
  expect(
    receiptFound(row, 'APPROVE', [{ ...row, handled: true, decision: '同意' }]),
  ).toBe(true);
  expect(
    receiptFound(row, 'APPROVE', [{ ...row, handled: true, decision: '退回' }]),
  ).toBe(false);
  expect(
    receiptFound(row, 'APPROVE', [
      { ...row, handled: true, revision: 3, decision: '同意' },
    ]),
  ).toBe(false);
});

// 以本卡语言包渲染服务端的计薪周期，不改写金额精度。
vi.mock('@vben/locales', async () => {
  const { default: labels } = await import(
    '../../../../../locales/langs/zh-CN/personnelDetail.json'
  );
  return {
    $t: (key: string) =>
      labels[key.replace('personnelDetail.', '') as keyof typeof labels],
  };
});
it('审批入职以业务文字显示元、月、天和小时', () => {
  expect(amount('6300.00', 'CNY', 'MONTH')).toBe('6300.00 元/月');
  expect(amount('12.10', 'CNY', 'HOUR')).toBe('12.10 元/小时');
  expect(amount('175', 'CNY', 'DAY')).toBe('175 元/天');
  expect(amount('12.00')).toBe('12.00');
});

// 撤销误合并和合并共用核对组件，事项显示和执行说明相反。
it('按撤销原单展示拆回，不把撤销显示为合并', () => {
  const remove = panelFor('pending', { kind: 'SPLIT', title: '合并档案' });
  expect(remove?.key).toBe('SPLIT');
  expect(remove?.title).toBe('撤销误合并');
  expect(panelFor('pending', { title: '撤销误合并' })?.key).toBe('SPLIT');
  expect(remove?.panel).toBe(panelFor('pending', { kind: 'MERGE' })?.panel);
});

// 后端保留原办理路由，列表、筛选和已办按业务动作区分。
it.each([
  ['RESOLUTION', 'SPLIT', '撤销误合并'],
  ['RESOLUTION', 'MERGE', '合并档案'],
  ['MOVE', 'END_SUPPORT', '支援提前结束'],
])('工作台 %s 按 %s 核对具体单据', (kind, documentKind, title) => {
  const registration = panelFor('pending', { kind, documentKind });
  expect(registration?.key).toBe(documentKind);
  expect(registration?.title).toBe(title);
});

// 抽屉标题也使用工作台语言包，不能把中文筛选值直接当成英文界面标题。
it.each([
  ['RESOLUTION', 'MERGE', 'MERGE', ['合并档案', 'Merge records']],
  ['RESOLUTION', 'SPLIT', 'SPLIT', ['撤销误合并', 'Undo mistaken merge']],
  ['MOVE', 'TRANSFER', 'MOVE', ['员工异动', 'Job change']],
  [
    'MOVE',
    'END_SUPPORT',
    'END_SUPPORT',
    ['支援提前结束', 'End temporary assignment early'],
  ],
] as const)(
  '按 %s 的 %s 方向取审批标题',
  (kind, documentKind, key, [title, english]) => {
    expect(specificMatter({ kind, documentKind, title })).toBe(key);
    expect(zh[key]).toBe(title);
    expect(en[key]).toBe(english);
  },
);
