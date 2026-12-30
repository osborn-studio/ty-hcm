import type { DailyRow } from '../personnel/roster-daily';
import type { Row } from './list';

// 图46离职申请只使用当前工作定位和获权的交接信息。
import type { PersonnelGroups } from '#/api';

type Post = Partial<NonNullable<DailyRow['posts']>[number]>;
export type Employee = {
  actionObjects?: Record<string, string>; // 详情授权的发起依据
  employmentVersion?: string; // 原工作版本
  events?: Post[]; // 历次安排
  exitOptions?: {
    businessDay?: string; // 公司当天
    latestChange?: string; // 最近变动
    lockedThrough?: string; // 已锁至
    owners?: { name?: string; owner?: string }[]; // 可选负责人
    permanentlyLocked?: boolean; // 无止日的锁定期
  };
  latestChange?: string; // 最近变动生效日期
  locks?: { from: string; to: string }[]; // 已锁期间
  posts?: Post[]; // 当前工作
} & Omit<DailyRow, 'events' | 'exitOptions' | 'posts'>;

type Issue = Parameters<PersonnelGroups['exit']['IssuePersonnelExit']>[0];
export type Handover = NonNullable<Issue['handovers']>[number];
export interface Draft {
  lastDay: string; // 最后工作日
  reason: string; // 原因类别
  explanation: string; // 原因说明
  handovers: Handover[]; // HR 新增交接
}
export const reasons = [
  'PERSONAL',
  'CONTRACT_END',
  'INTERNSHIP_END',
  'DISMISSAL',
  'OTHER',
];

// 公历校验仅做日期文本往返，不使用浏览器当天。
export function validDay(day: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return false;
  const date = new Date(`${day}T00:00:00Z`);
  return (
    Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === day
  );
}

// 已核准起日是可选日期，已锁至的当日不可选。只对公司返回的日历值做运算。
function afterLock(day: string) {
  const date = new Date(`${day}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + 1);
  return date.toISOString().slice(0, 10);
}

// 分段锁可能相接或重叠。按起日推进到首个空档，不改变原顺序。
function nextOpen(day: string | undefined, locks: Employee['locks'] = []) {
  if (!day) return;
  let first = day;
  for (const { from, to } of [...locks].sort((a, b) =>
    a.from.localeCompare(b.from),
  )) {
    if (from > first) break;
    if (first <= to && validDay(to)) first = afterLock(to);
  }
  return first;
}

// 支援与兼岗的自然结束不算新的变动。未提供边界时不猜测。
export function dateBounds(employee: Employee) {
  const options = employee.exitOptions;
  if (options?.permanentlyLocked) return { permanent: true };
  const starts = (employee.events ?? [])
    .filter((e) => ['PART_TIME', 'SECONDMENT'].includes(e.kind ?? ''))
    .map((e) => e.from);
  const dates = [options?.latestChange ?? employee.latestChange, ...starts];
  const change = dates
    .filter((d): d is string => !!d && validDay(d))
    .sort()
    .at(-1);
  const lock = options?.lockedThrough;
  const unlocked = lock && validDay(lock) ? afterLock(lock) : undefined;
  const first = unlocked && (!change || unlocked > change) ? unlocked : change;
  return { first: nextOpen(first, employee.locks), change, lock };
}

// 只核对变动起日，支援结束和回店都不抬高下限。
export function dateProblem(employee: Employee, day: string) {
  if (!validDay(day)) return 'badDate';
  const { permanent, change, lock } = dateBounds(employee);
  if (permanent) return 'permanentLock';
  if (change && day < change) return 'beforeChange';
  if (lock && day <= lock) return 'locked';
  if (employee.locks?.some((x) => x.from <= day && day <= x.to))
    return 'locked';
}

// 兼岗、支援按自然止日和最后工作日较早者显示，包含补办涉及的已结束安排。
export function endings(employee: Employee, day: string) {
  const seen = new Set<string>();
  const posts = [...(employee.posts ?? []), ...(employee.events ?? [])];
  return posts.flatMap((p) => {
    if (!p.kind || !['PART_TIME', 'SECONDMENT'].includes(p.kind) || !day)
      return [];
    const name = [p.names?.store, p.names?.position]
      .filter(Boolean)
      .join(' · ');
    const key = JSON.stringify([p.kind, p.from, p.lastDay, p.fields, name]);
    if (seen.has(key)) return [];
    seen.add(key);
    const until = p.lastDay && p.lastDay < day ? p.lastDay : day;
    return [{ kind: p.kind, name, until }];
  });
}

// 完成和未完成都必须由经办明确填写。
function incomplete(x: Handover, options?: Employee['exitOptions']) {
  if (options && !options.owners?.some((o) => o.name && o.owner === x.owner))
    return true;
  return (
    !x.title?.trim() || !x.note?.trim() || !x.owner || x.completed === undefined
  );
}

// 未完成的交接仍可送审，每项由 HR 指定责任人。
export function issueProblem(employee: Employee, draft: Draft) {
  if (
    !employee.actions?.includes('exit') ||
    !employee.employmentNo ||
    !employee.employmentVersion ||
    !employee.actionObjects?.exit
  )
    return 'chooseAgain';
  if (!reasons.includes(draft.reason) || !draft.explanation.trim())
    return 'required';
  if (draft.handovers.some((x) => incomplete(x, employee.exitOptions)))
    return 'missingItem';
  return dateProblem(employee, draft.lastDay);
}

// 不转发名册上其他字段和交接展示名称。
export function draftBody(employee: Employee, draft: Draft) {
  return {
    objectId: employee.actionObjects?.exit,
    employmentNo: employee.employmentNo,
    expectedVersion: employee.employmentVersion,
    lastDay: draft.lastDay,
    reason: draft.reason,
    explanation: draft.explanation.trim(),
    handovers: draft.handovers.map((x) => ({
      title: x.title?.trim(),
      owner: x.owner,
      note: x.note?.trim(),
      completed: x.completed,
    })),
  };
}

// 修订定位不同于原工作和办理登记。
export function revisionTarget(
  row: Pick<Row, 'caseId' | 'revisionId' | 'revisionNo' | 'version'>,
) {
  const { caseId, revisionId, revisionNo, version: expectedVersion } = row;
  if (!caseId || !revisionId || !revisionNo || !expectedVersion)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return { caseId, revisionId, revisionNo, expectedVersion };
}
