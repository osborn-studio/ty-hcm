// 提交前的检查只取授权摘要，不展示内部编号或拟发工号。
import type { ApprovalTarget } from './approval';
import type { View } from './decision';

import { payUnit } from '../../personnel/detail/pay-unit';
import { label } from './display';

type Names = Record<string, string>;
const notices = {
  clear: 'clear',
  former: 'rehire',
  active: 'reuse',
  sameCompany: 'transfer',
  name: 'sameName',
  restricted: 'contact',
  failure: 'checkAgain',
};

interface Match {
  kind: keyof typeof notices; // 后端核定的查重结论
  name?: string; // 可见的档案姓名
  store?: string; // 可见门店
  position?: string; // 可见岗位
  lastDay?: string; // 最后工作日
}

// 身份不可信或无权时直接返回固定指引，不保留候选信息。
export function duplicate(match: Match) {
  const word = notices[match.kind];
  if (!['active', 'former', 'sameCompany'].includes(match.kind))
    return { word, details: [] };
  const details = [
    match.name,
    match.store,
    match.position,
    match.lastDay,
  ].filter(Boolean);
  return { word, details };
}

// 只映射核准的五种提示，未知结果绝不视为可申请。
export function staff(result?: string) {
  const words: Record<string, string> = {
    沿用: 'staffKeep',
    可申请: 'staffApply',
    暂无余量: 'staffFull',
    待核实: 'staffCheck',
    已用尽: 'staffUsed',
  };
  const word = result ? words[result] : undefined;
  if (!word) return;
  return { word, ready: result === '沿用' || result === '可申请' };
}

// 门店和岗位仅按获准名称显示。
function place(names: Names) {
  return [names.store, names.position].filter(Boolean).join(' · ');
}

// 余量属于预检结果，不覆盖已保存的核验项。
export function vacancy(names: Names, count?: string) {
  if (!count || !/^\d+$/.test(count)) return;
  return {
    word: count === '0' ? 'noVacancy' : 'available',
    place: place(names),
    count,
  };
}

// 是否占编与剩余编制分开显示。
function balance(terms: Names) {
  if (terms.balance === 'COUNT') return label('count');
  if (terms.balance === 'EXEMPT')
    return [label('exempt'), terms.exemptReason].filter(Boolean).join(' · ');
}

// 金额按原始文本展示，保留精度。单位写「元/月」这样的名称，不写代号。
function amount(terms: Names) {
  if (!terms.salary) return;
  return [terms.salary, payUnit(terms.currency, terms.unit)]
    .filter(Boolean)
    .join(' ');
}

interface Term {
  item?: string; // 默认遮住的项目，用于点「查看」
  key: string; // 标题
  unit?: string; // 遮住时仍显示的单位
  value: string; // 可直接显示的内容
}

// 送审后按办理详情读取，工资只有遮住的一项，核验时照旧直接显示。
function maskedPay({ arrangement: terms, masked }: Partial<View>): Term[] {
  if (terms?.salary || masked?.salary === undefined) return [];
  const unit = payUnit(terms?.currency, terms?.unit);
  return [{ key: 'salary', value: '', item: 'salary', unit }];
}

// 工资沿用原文，单位、姓名和门店按名称显示。
export function arrangement(view: Partial<View>): Term[] {
  const names = view.names ?? {};
  const terms = view.arrangement ?? {};
  const rows = {
    company: names.company,
    place: place(names),
    department: names.department,
    relation: names.relation,
    date: terms.date,
    probationEnd: terms.probationEnd,
    payGroup: names.payGroup,
    salary: amount(terms),
    supervisor: names.supervisor,
    balance: balance(terms),
    worksite: names.worksite,
  };
  return Object.entries(rows).flatMap(([key, value]): Term[] => {
    if (key === 'salary' && !value) return maskedPay(view);
    return value ? [{ key, value }] : [];
  });
}
// 接口文案与任务卡的五个工号提示一一对应。
const results: Record<string, string> = {
  沿用原工号: '沿用',
  可申请新工号: '可申请',
  暂时没有余量: '暂无余量',
  五位工号已用尽: '已用尽',
  工号待核实: '待核实',
};
const matches: Record<string, Match['kind']> = {
  NONE: 'clear',
  REHIRE: 'former',
  EXISTING: 'active',
  MOVE: 'sameCompany',
  WAIT: 'name',
  CONTACT: 'restricted',
  CONFLICT: 'restricted',
};

// 免占单即使没有空缺也不占编制，不显示预留承诺。
function seat(view: Partial<View>) {
  if (view.arrangement?.balance === 'EXEMPT') return;
  const count = view.positionFree;
  return vacancy(
    view.names ?? {},
    count === undefined ? undefined : String(Math.max(0, count)),
  );
}

// 仅在本次获准核验且仍有待核项时提示保存，审批人缺失另按预检原因展示。
function awaitingSave(view: Partial<View>) {
  return Boolean(
    view.actions?.includes('VERIFY') &&
      !view.actions.includes('SUBMIT') &&
      view.items?.some((row) => row.state === 'PENDING'),
  );
}

// 只用后端核准的结论。门店岗位仅取本单名称，绝不组装对方信息。
export function preflight(view: Partial<View>) {
  const number = staff(results[view.numberStatus ?? '']);
  const kind = matches[view.duplicate ?? ''];
  const match = view.duplicate
    ? duplicate({ kind: kind ?? 'failure' })
    : undefined;
  const capacity = seat(view);
  const blockers = view.blockers ?? [];
  const issues = blockers.flatMap((code) => {
    if (code === 'SUPERVISOR') return ['noSupervisor'];
    if (code === 'APPROVER') return ['noApprover'];
    if (code === 'CONFLICT') return ['conflictCase'];
    if (code === 'CAPACITY' && !capacity) return ['capacityBlocked'];
    return [];
  });
  const blocked = blockers.length > 0 || number?.ready === false;
  return {
    number,
    match,
    capacity,
    issues,
    blocked,
    saveFirst: awaitingSave(view),
  };
}

// 审批版本与核验资料版本独立，不允许相互代替。
export function approvalTarget(
  view: Partial<View>,
  action: ApprovalTarget['action'],
): ApprovalTarget | undefined {
  const { actions, revisionNo, expectedVersion, generation, target } = view;
  if (
    !actions?.includes(action) ||
    !target?.caseId ||
    !revisionNo ||
    !expectedVersion
  )
    return;
  if (action === 'WITHDRAW' && generation === undefined) return;
  return {
    action,
    caseId: target.caseId,
    revisionNo,
    expectedVersion,
    generation: generation ?? 0,
  };
}
