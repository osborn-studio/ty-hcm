import type { Ticket } from './desk';

// 审批页对照仅从已授权列取值。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { amount, specificMatter } from './registry';

export type CompareReply = PersonnelResult<
  PersonnelGroups['approval']['ReadPersonnelPageCompare']
>;
export type Comparison = {
  actions?: string[]; // 本次允许办理的动作
  changedFields?: string[]; // 上次提交后有变动的项目
  generation?: number; // 任务代次
  proof?: { assetId?: string; category?: string; edition?: string }; // 改名证明定位
} & Partial<NonNullable<CompareReply['comparison']>>;
type Pay = Partial<
  PersonnelResult<PersonnelGroups['move']['ReadPersonnelMovePay']>
>;

// 原离职申请的类别需要翻译，改日期、取消和其他单据的说明按原文展示。
export function applicationReason(
  row: Ticket,
  reason: string | undefined,
  translate: (value: string) => string,
) {
  const exit = row.kind ? row.kind === 'EXIT' : row.title === '员工离职';
  return exit && !specificMatter(row) && reason ? translate(reason) : reason;
}

// 当前审批动作必须同时来自这次回读和原行。
export function currentTicket(row: Ticket, detail: Comparison) {
  const actions =
    detail.actions?.filter((action) => row.actions?.includes(action)) ??
    (detail.generation === undefined ? row.actions : []);
  return { ...row, actions, generation: detail.generation ?? row.generation };
}

// 接收店使用独立四列投影，不与终审资料合并。
export function employeeFields(reply: Partial<CompareReply>) {
  return {
    employeeName: reply.name,
    staffNo: reply.staffNo,
    effectiveOn: reply.date,
    position: reply.position,
  };
}

// 列名与业务语义的固定映射，忽略未登记的其他资料。
const keys: Record<string, string> = {
  company: 'company',
  department: 'department',
  store: 'store',
  position: 'position',
  payGroup: 'payGroup',
  relation: 'relation',
  status: 'status',
  grade: 'grade',
  date: 'date',
  probationEnd: 'probationEnd',
  lastDay: 'lastDay',
  reason: 'exitReason',
  exitReason: 'exitReason',
  name: 'employeeName',
  'identity.number': 'documentNo',
  'identity.kind': 'documentType',
  salary: 'salary',
  seat: 'seat',
  exemptReason: 'exemptReason',
  phone: 'phone',
};

// 只标服务端指定的重提变化，绝不推测隐藏字段。
export function revisionKeys(detail: Comparison) {
  return (
    detail.changedFields?.flatMap((field) =>
      keys[field] ? [keys[field]] : [],
    ) ?? []
  );
}

// 变更前后的金额与单位由薪资读取分别返回。
export function changes(detail: Comparison, pay?: Pay) {
  const rows = Object.entries(keys)
    .map(([field, key]) => ({
      key,
      before: detail.before?.[field],
      after: detail.after?.[field],
    }))
    .filter((item) => item.key !== 'salary' && (item.before || item.after));
  if (detail.payComparison && pay)
    rows.push({
      key: 'salary',
      before: amount(pay.before, pay.currency, pay.unit),
      after: amount(pay.after, pay.afterCurrency, pay.afterUnit),
    });
  return rows;
}
type Post = Partial<NonNullable<Comparison['posts']>[number]>;

// 优先使用本次审批修订的免占依据，老单可使用审批用途的安排。
export function exemption(detail: Comparison, original?: string) {
  return detail.after?.exemptReason ?? original;
}

// 核验结论只取当代的附件和核卡结果。
export function entryChecks(detail: Comparison) {
  return {
    bankVerified: detail.cardCheck === '已核验',
    registration: detail.checks?.registration,
    materials: detail.checks?.materials,
    numberCheck: detail.numberCheck,
  };
}

// 按岗保留重叠期间和编制增减，不将内部定位传给视图。
export function postFields(post: Post) {
  const { store, position, first, last, originalLast, proposedLast, change } =
    post;
  const { capacity, used, held, available, shortage } = post;
  return {
    store,
    position,
    first,
    last,
    originalLast,
    proposedLast,
    change,
    capacity,
    used,
    held,
    available,
    shortage,
  };
}
