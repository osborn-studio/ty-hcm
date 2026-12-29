import type { Comparison } from '../personnel/approval/comparison';
import type { Draft, Employee, Intent, Position } from './intent';
import type { Row } from './list';
import type { Pay } from './review';
import type { Group } from './rules';

// 送审前和修改时按原单读取，不用待办审批资料替代原稿。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { location } from './commands';
import { kinds } from './list';
import { review } from './review';
import { overlaps } from './rules';

type Read = PersonnelGroups['approval']['ReadPersonnelPageCompare'];
type Move = PersonnelGroups['move'];
type Receipt = Partial<PersonnelResult<Move['CreatePersonnelMove']>>;
export interface Revision {
  day?: string; // 账套日期
  employee?: Employee; // 可办理的原工作
  // 获准回填的原稿，可缺失未展示的目标信息。
  draft?: {
    move?: {
      target?: Partial<NonNullable<NonNullable<Intent['move']>['target']>>;
    } & Omit<NonNullable<Intent['move']>, 'target'>;
  } & Omit<Intent, 'move'>;
  comparison?: Comparison; // 逐岗核查，包括已获权冲突
}

// 旧定位和错误的原工作不能用于本次编辑。
function stale(): never {
  throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
}

// 原稿定位与终审读取区分，版本按原始十进制字符串传输。
export async function readRevision(
  row: Row,
  read: Read,
  pay?: Move['ReadPersonnelMovePay'],
) {
  if (!row.revisionId) stale();
  const request = { ...location(row), revisionId: row.revisionId };
  // 已终审的执行单只查对照，原稿的工资授权不延伸到执行人。
  const result = pay
    ? await review(request, read, pay)
    : { reply: await read(request), pay: undefined };
  const reply: Revision & typeof result.reply = result.reply;
  return { ...result, reply };
}

// 只按同一单号接纳回执，不从创建或审批成功推断已生效。
export function submitRow(receipt: Receipt, prior?: Row): Row {
  const { caseId, revisionId, revisionNo, version, generation, state } =
    receipt;
  if (!caseId || !revisionId || !revisionNo || !version || state !== 'DRAFT')
    stale();
  if (prior && (prior.caseId !== caseId || prior.revisionId !== revisionId))
    stale();
  return {
    caseId,
    revisionId,
    revisionNo,
    version,
    generation: String(generation ?? 0),
  };
}

// 原单明确免占而未列岗位时，仅允许按唯一的在岗记录恢复。
function exemptions(relation: Intent['relation'], employee: Employee) {
  if (relation?.occupy !== false || relation.exemptSegments?.length)
    return relation?.exemptSegments;
  const posts = overlaps(employee.posts ?? [], relation.effectiveOn ?? '');
  if (posts.length !== 1 || !posts[0]?.segmentNo) stale();
  return [posts[0].segmentNo];
}

// 未变更工资组时沿用原组，不把空字符串当作新组。
function savedGroup(draft: NonNullable<Revision['draft']>, employee: Employee) {
  const { move, relation } = draft;
  const group = relation
    ? relation.payGroup || employee.fields?.payGroup
    : move?.target?.payGroup;
  return group ? { group } : undefined;
}

// 新增兼岗、跨店调动均从原选择恢复，须再校验当日候选。
function selection(draft: NonNullable<Revision['draft']>, employee: Employee) {
  const { move, assignment, relation } = draft;
  const reason = assignment?.exemptReason ?? relation?.exemptReason;
  const target = move?.target;
  const position = target?.position ?? assignment?.positionKey;
  const department = target?.departmentId ?? assignment?.departmentId;
  // 免占说明只使用这份原稿返回的内容。
  return {
    restored: true,
    targetObjectId: target?.objectId ?? assignment?.targetObjectId,
    post: position ? { position, department } : undefined,
    group: savedGroup(draft, employee),
    amount: move?.amount ?? relation?.amount,
    relation: relation?.relation,
    lastDay: assignment?.lastDay,
    occupy: target?.occupy ?? assignment?.occupy,
    exemptSegments: exemptions(relation, employee),
    exemptReason: target?.exemptReason ?? reason,
  };
}

// 工资只读本次原单的专用查阅结果，不修改名册资料。
export function resume(value: Revision, pay?: Pay): Draft {
  const draft = restoreDraft(value);
  if (!value.comparison?.payComparison || !pay?.after || !pay.before)
    return draft;
  const employee = draft.employee;
  draft.employee = {
    ...employee,
    salary: pay.before,
    salaryUnit: pay.unit ?? employee.salaryUnit,
    currency: pay.currency ?? employee.currency,
  };
  draft.amount = pay.after;
  return draft;
}

// 退回后仍为原员工、原工作、原类型，末日不替换成今天。
function restoreDraft({
  employee,
  draft,
  day: today,
  comparison,
}: Revision): Draft {
  if (!employee?.employmentNo || !today || !draft) stale();
  const { move, assignment, assignmentEnd, relation } = draft;
  const source = move ?? assignment ?? assignmentEnd ?? relation;
  if (source?.employmentNo !== employee.employmentNo) stale();
  const { kind, day } = timing(draft, comparison);
  return {
    ...selection(draft, employee),
    employee,
    today,
    day: day ?? '',
    kind,
    reason: source.reason ?? '',
    company: move?.target?.company ?? employee.fields?.company,
    store: move?.target || assignment ? undefined : employee.fields?.store,
    segmentNo: assignmentEnd?.segmentNo,
  };
}

// 原止日与生效日期都是原文，不能改为修改当天。
function timing(
  draft: NonNullable<Revision['draft']>,
  comparison?: Revision['comparison'],
) {
  const { move, assignment, assignmentEnd, relation } = draft;
  const axis =
    (move?.promotion ? 'GRADE' : move?.kind) ??
    assignment?.kind ??
    (relation ? 'RELATION' : comparison?.kind);
  const kind = kinds.find((k) => k === axis);
  if (!kind) stale();
  const day =
    move?.effectiveOn ??
    assignment?.effectiveOn ??
    assignmentEnd?.lastDay ??
    relation?.effectiveOn;
  return { kind, day };
}

// 仅保留目录中仍可选且部门匹配的岗位。
export function recover(old: Draft, posts: Position[], groups: Group[]) {
  const post = posts.find(
    (p) =>
      p.position === old.post?.position &&
      p.department === old.post?.department,
  );
  const group = groups.find((g) => g.group === old.group?.group);
  return {
    post,
    group,
    occupy: post ? old.occupy : undefined,
    amount: group ? old.amount : undefined,
    exemptReason: old.exemptReason,
    exemptSegments: old.exemptSegments,
  };
}

// 翻页只在显式定位原单时进行，旧列表快照不能用于查最新版本。
export async function freshRow(
  caseId: string,
  list: Move['ListPersonnelMoves'],
) {
  let snapshot: string | undefined;
  if (!caseId) stale();
  for (let page = 1; ; page++) {
    const reply = await list({ page, pageSize: 20, snapshot });
    if (snapshot && reply.snapshot !== snapshot) stale();
    const row = reply.items?.find((item) => item.caseId === caseId);
    if (row) return row;
    if (
      !reply.items?.length ||
      page * 20 >= Number(reply.total) ||
      !reply.snapshot
    )
      break;
    snapshot = reply.snapshot;
  }
  return stale();
}
