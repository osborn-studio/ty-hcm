import type { Entry, Tab, Ticket } from './desk';

// 单据登记表。按服务端类型加载面板，不从角色、门店或人员关系推断操作。
import type { Component } from 'vue';
import { defineAsyncComponent } from 'vue';

import { payUnit } from '../detail/pay-unit';

interface Registration {
  key: string; // 单据类型
  title: string; // 旧版接口按事项名称精确过滤
  panel: Component; // 详情和办理面板
  route?: string; // 经办列表
  review?: boolean; // 独立核对命令
  kinds?: string[]; // 共用面板的细分类
  action?: string; // 独立核对入口
}

// 通用变动审批投影。
const comparePanel = defineAsyncComponent(() => import('./change-panel.vue'));

// 仅在受阻页签使用，不列入事项下拉，也不挂通用同意和退回。
const blockedPanel: Registration = {
  key: 'BLOCKED',
  title: '卡住的单据',
  review: true,
  panel: defineAsyncComponent(
    () => import('../../workbench/pending/blocked/index.vue'),
  ),
};

// 四种申请共用离职详情和原单路由，按具体事项独立查询。
const exitMatters = [
  { key: 'RESCHEDULE_EXIT', title: '改离职日期' },
  { key: 'CANCEL_EXIT', title: '取消离职' },
  { key: 'RESTORE_EXIT', title: '离职日期延后' },
  { key: 'REVOKE_EXIT', title: '撤销离职' },
];

// 普通单据保持原有登记方式。
export const panels: Registration[] = [
  {
    key: 'ENTRY_DATE',
    title: '入职改期',
    route: 'PersonnelEntry',
    panel: defineAsyncComponent(
      () => import('../../personnel-entry/reschedule/approval.vue'),
    ),
  },
  {
    key: 'ENTRY',
    title: '员工入职',
    route: 'PersonnelEntry',
    panel: defineAsyncComponent(() => import('./entry-panel.vue')),
  },
  {
    key: 'MOVE',
    title: '员工异动',
    route: 'PersonnelMove',
    panel: comparePanel,
  },
  {
    key: 'EXIT',
    title: '员工离职',
    route: 'PersonnelExit',
    panel: comparePanel,
    kinds: ['EXIT_DATE', 'EXIT_CANCEL', 'EXIT_CORRECT', 'EXIT_REPLACE'],
  },
  ...exitMatters.map((entry) => ({
    ...entry,
    route: 'PersonnelExit',
    panel: comparePanel,
  })),
  {
    key: 'ENTRY_DATE',
    title: '改入职日期',
    route: 'PersonnelEntry',
    panel: comparePanel,
  },
  {
    key: 'NAME_REVIEW',
    kinds: ['NAME'],
    title: '同名核对',
    action: 'REVIEW_NAME',
    panel: defineAsyncComponent(() => import('./name-panel.vue')),
    review: true,
  },
  {
    key: 'OLD_STAFF',
    title: '核实原工号',
    action: 'OLD_STAFF',
    panel: defineAsyncComponent(() => import('./old-panel.vue')),
    review: true,
  },
  {
    key: 'CARD',
    title: '银行卡核对',
    action: 'CHECK_CARD',
    panel: defineAsyncComponent(() => import('./card-panel.vue')),
    review: true,
  },
  {
    key: 'OPENING',
    title: '核对在职员工名单',
    panel: defineAsyncComponent(() => import('./opening-panel.vue')),
    review: true,
  },
  { key: 'IDENTITY', title: '姓名证件更正', panel: comparePanel },
  {
    key: 'MERGE',
    title: '合并档案',
    panel: comparePanel,
    kinds: ['RESOLUTION'],
  },
  { key: 'SPLIT', title: '撤销误合并', panel: comparePanel },
  {
    key: 'END_SUPPORT',
    title: '支援提前结束',
    panel: comparePanel,
    route: 'PersonnelMove',
  },
];

// 同属员工离职时优先取本次申请类型，旧版工作台只返回中文事项。
function exitMatter(row: Ticket) {
  const match = (kind?: string) =>
    exitMatters.find((item) => item.key === kind)?.key;
  if (row.kind && row.kind !== 'EXIT' && !match(row.kind)) return;
  // 受阻时 CORRECT_EXIT 是处置分类，撤销和只补历史的延后都可能返回它。
  if (!row.kind || row.documentKind === 'CORRECT_EXIT')
    return exitMatters.find((item) => item.title === row.title)?.key;
  return match(row.documentKind) ?? match(row.kind);
}

// 合拆使用相同路由，支援提前结束仍回到异动列表。
export function specificMatter(row: Ticket) {
  if (row.kind === 'RESOLUTION' && row.documentKind === 'SPLIT') return 'SPLIT';
  if (row.kind === 'RESOLUTION' && row.documentKind === 'MERGE') return 'MERGE';
  if (row.kind === 'MOVE' && row.documentKind === 'END_SUPPORT')
    return 'END_SUPPORT';
  if (row.kind === 'MOVE' && row.title === '员工异动') return 'MOVE';
  if (row.kind === 'SPLIT' || row.kind === 'END_SUPPORT') return row.kind;
  if (!row.kind && row.title === '撤销误合并') return 'SPLIT';
  if (!row.kind && row.title === '支援提前结束') return 'END_SUPPORT';
  return exitMatter(row);
}

// 新契约优先使用稳定类型，旧单据沿用工作台事项。
export function registration(row: Ticket) {
  const kind = specificMatter(row) ?? row.kind;
  return (
    panels.find((item) => item.action && row.actions?.includes(item.action)) ??
    panels.find((item) =>
      kind
        ? item.key === kind || item.kinds?.includes(kind)
        : item.title === row.title,
    )
  );
}

// 仅首次入职可提示释放编制，其他单据只释放本次新增的预留。
export function returnImpact(row: Ticket) {
  return registration(row)?.key === 'ENTRY'
    ? 'entryReturnImpact'
    : 'returnImpact';
}

// 历史与经办视图只使用工作台返回的本人可见列。
export function panelFor(tab: Tab, row: Ticket) {
  if (tab === 'blocked') return blockedPanel;
  return tab === 'pending' ? registration(row) : undefined;
}

// 按线稿保留各入口的列顺序。
const fields = {
  blocked: [
    'storeName',
    'positionName',
    'content',
    'effectiveOn',
    'blockedStep',
    'blockedReason',
    'blockedSince',
    'submitter',
  ],
  pending: [
    'storeName',
    'positionName',
    'content',
    'effectiveOn',
    'submitter',
    'submittedAt',
    'requiredAction',
  ],
  mine: ['content', 'submittedAt', 'progress', 'waiting'],
  handled: ['content', 'decision', 'handledAt', 'opinion'],
} as const;

// 整页未获准的列不进入列设置。
export function columnsFor(tab: Tab, rows: Ticket[]) {
  const keys: (keyof Ticket)[] = [
    'title',
    'employeeName',
    'staffNo',
    ...fields[tab],
  ];
  return [
    // 待办说明并在等待列内，只有说明时也要显示这一列。
    ...keys.filter((key) =>
      rows.some((row) =>
        Boolean(row[key] || (key === 'waiting' && row.situation)),
      ),
    ),
    'actions',
  ];
}

// 金额按原文显示单位，缺项不推断币种和周期。
export function amount(value?: string, currency?: string, unit?: string) {
  return value
    ? [value, payUnit(currency, unit)].filter(Boolean).join(' ')
    : undefined;
}

// 名称缺失时不回退到业务编码。
export function workFields(data: Entry) {
  const { names = {}, arrangement = {} } = data;
  return {
    company: names.company,
    department: names.department,
    store: names.store,
    position: names.position,
    date: arrangement.date,
    probationEnd: arrangement.probationEnd,
    relation: names.relation,
    supervisor: names.supervisor,
    worksite: names.worksite,
    payGroup: names.payGroup,
    salary: amount(arrangement.salary, arrangement.currency, arrangement.unit),
  };
}

// 回查本人处理结果，不能以待办消失作为成功。
export function receiptFound(row: Ticket, action: string, items: Ticket[]) {
  return items.some((item) => {
    if (item.caseId !== row.caseId || item.revision !== row.revision)
      return false;
    // 执行结果未知时，只认同一原单同一修订已实际生效。
    if (action === 'DISPATCH') return item.execution === 'APPLIED';
    if (action === 'WITHDRAW') return item.mine && item.state === 'WITHDRAWN';
    return (
      item.handled &&
      item.decision === (action === 'RETURN' ? '退回' : '同意') &&
      item.step === row.step &&
      item.generation === row.generation
    );
  });
}
