import type { Draft, Employee } from './issue';
import type { Link, RawRow, Row } from './list';

// 图45、46把服务端的在办编号、清除期限与草稿映射为办理内容。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { copyDraft } from './draft';
import { revisionTarget } from './issue';

type Query = Parameters<
  PersonnelGroups['approval']['ReadPersonnelPageCompare']
>[0];
type Body = Parameters<PersonnelGroups['exit']['IssuePersonnelExit']>[0];
type Compare = PersonnelResult<
  PersonnelGroups['approval']['ReadPersonnelPageCompare']
>;
type Reply = {
  draft?: { exit?: Body }; // 经办获权原稿
  employee?: Employee; // 原单获权工作
} & Partial<Omit<Compare, 'draft' | 'employee'>>;
export interface Editing {
  original: Draft; // 本次回读
  person: Employee; // 重新核验的工作
  row: Row; // 最新定位
}

// 仅显示当前获权经办人的补核要求，不以浏览器日期推断。
export function requiresRecheck(link: Link) {
  return (
    link.active === true && link.actions?.includes('RECHECK_EXIT') === true
  );
}

// 只对仍在办理且可撤回的关联单开放撤回。
export function rowFor(source: RawRow): Row {
  const { linked: history, businessDay: today, ...row } = source;
  const linked = history?.find((x) => x.active && x.kind !== 'EXIT');
  const actions = [...(row.actions ?? [])];
  if (linked?.actions?.includes('WITHDRAW')) actions.push('WITHDRAW_CHANGE');
  if (linked && requiresRecheck(linked)) actions.push('RECHECK_EXIT');
  return { ...row, actions, today, linked, history, changePending: !!linked };
}

// 审批通过后仍可能执行受阻，两个状态都要保留。
export function linkProgress(link: Link) {
  const values = [link.state, link.execution].filter((x): x is string => !!x);
  return [...new Set(values)];
}

// 暂缓优先于预计清除日，无字段不展示。
export function retention(row: Row) {
  if (row.purgeHold) return { key: 'reasonForHold', value: row.purgeHold };
  if (row.purgeOn) return { key: 'purgeOn', value: row.purgeOn };
}

// 已锁至该日时包含当日，空值不虚构锁期。
export function prepareEmployee(employee: Employee): Employee {
  const { lockedThrough, latestChange } = employee.exitOptions ?? {};
  const locks = lockedThrough
    ? [{ from: '', to: lockedThrough }]
    : employee.locks;
  return {
    ...employee,
    locks,
    latestChange: latestChange ?? employee.latestChange,
  };
}

// 仅显示有姓名和有效定位的交接人。
export function responsibleChoices(employee?: Employee) {
  return (employee?.exitOptions?.owners ?? []).flatMap(({ name, owner }) =>
    name && owner ? [{ label: name, value: owner }] : [],
  );
}

// 错人、原稿缺失、失权时不能自行重建原单。
function stale(): never {
  throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
}

// 草稿只回填业务正文，定位按最新授权工作核对。
export function resume(reply: Reply) {
  const { employee } = reply;
  const exit = reply.draft?.exit;
  if (
    !employee?.employmentNo ||
    !exit ||
    exit.employmentNo !== employee.employmentNo
  )
    stale();
  const { reason = '', lastDay = '', explanation = '', handovers = [] } = exit;
  const original = copyDraft({ reason, lastDay, explanation, handovers });
  return { original, person: prepareEmployee(employee) };
}

// 409 后仅在原授权页中重找同一单。读取后仍等待经办明确选择。
export async function latestDraft(
  row: Row,
  reload: () => Promise<Row[]>,
  read: (query: Query) => Promise<Reply>,
) {
  const rows = await reload();
  const fresh = rows.find((item) => item.caseId === row.caseId);
  if (!fresh?.actions?.includes('EDIT')) stale();
  const detail = await read(revisionTarget(fresh));
  return { row: fresh, ...resume(detail) };
}

// 新办由选人时的离职授权发起，已有原稿单独核对送审动作。
export function canSubmit(row?: Row) {
  return !row || !!row.actions?.includes('SUBMIT');
}
