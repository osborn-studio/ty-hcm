import type { Ticket } from './desk';

// 同名、换卡、原工号和整组名单采用各自的办理协议。
import type { PersonnelGroups, PersonnelResult } from '#/api';

export type NameTask = {
  candidateFields?: Record<string, string>; // 已有档案获准核对的列
  subjectFields?: Record<string, string>; // 本次申请人获准核对的列
} & Partial<PersonnelResult<PersonnelGroups['approval']['GetNameTask']>>;
export type Card = NonNullable<
  PersonnelResult<PersonnelGroups['roster']['ListCardReviews']>['items']
>[number];
export type Old = {
  companyName?: string;
  storeName?: string;
} & PersonnelResult<PersonnelGroups['entry']['ViewOldStaff']>;
export type Batch = NonNullable<
  PersonnelResult<PersonnelGroups['roster']['ListOpening']>['items']
>[number];
export type Person = NonNullable<
  PersonnelResult<PersonnelGroups['roster']['DetailOpening']>['items']
>[number];
export interface Review {
  action: string; // 本次核对结论
  reason?: string; // 说明
  requestId: string; // 同一次重试沿用
}
export type ResultEvents = {
  conflict: [message?: string];
  done: [];
  locked: [value: boolean];
};

// 本次任务缺关键字段时不交付任何写入。
function invalid(): never {
  throw Object.assign(new Error('PER_INVALID'), { code: 400 });
}

// 卡片按人、代次和待核单独立定位。
export function reviewTarget(row: Ticket) {
  return {
    personId: row.personId,
    generation: row.generation,
    reviewId: row.resultRef,
  };
}

// 同名任务始终采用详情中的当前候选，不能提交一个整组结论。
export function nameDecision(task: NameTask, verdict: string, note: string) {
  const { candidateId, reviewId, generation, version: expected } = task;
  const reason = note.trim();
  if (!reason || !candidateId || !reviewId || !generation || !expected)
    invalid();
  return { reviewId, candidateId, expected, generation, reason, verdict };
}

// 识别异常只能由人工核实并写明原因后通过。
export function cardChecks(
  hints: Record<string, string>,
  check: { explanation: string; owner: boolean; shown: boolean },
) {
  const values = Object.values(hints);
  const issue = values.find((code) =>
    ['BLURRED', 'DIFFERENCE', 'EXPIRED', 'UNNAMED'].includes(code),
  );
  const match = values.length > 0 && values.every((v) => v === 'MATCH');
  return {
    recognition: issue ?? (match ? 'MATCH' : 'UNAVAILABLE'),
    ready:
      check.shown &&
      check.owner &&
      (!issue || Boolean(check.explanation.trim())),
    explain: Boolean(issue),
  };
}

// 退补只传定位，不附核对通过凭据。
export function oldDecision(
  row: Ticket,
  decision: string,
  checks: Record<'company' | 'history' | 'number' | 'person', boolean>,
  readKey?: string,
) {
  const target = {
    revisionId: row.resultRef,
    expectedVersion: row.version,
    decision,
  };
  if (decision === 'RETURN') return target;
  if (!readKey || !Object.values(checks).every(Boolean)) invalid();
  return { ...target, ...checks, readKey };
}

// 只在获准核对在职名单时呈现卡号和银行名称。
const openingLabels: Record<string, string> = {
  name: 'employeeName',
  staffNo: 'staffNo',
  'identity.number': 'documentNo',
  companyName: 'company',
  storeName: 'store',
  positionName: 'position',
  'bank.name': 'bank',
  'bank.number': 'bankNumber',
  relation: 'relation',
  date: 'date',
  status: 'status',
  balance: 'seat',
  exemptReason: 'exemptReason',
};
// 明确区分组织名称和内部定位。
export function openingFields(values: Record<string, string> = {}) {
  return Object.fromEntries(
    Object.entries(values).flatMap(([key, value]) =>
      openingLabels[key] ? [[openingLabels[key], value]] : [],
    ),
  );
}

// 核对每个人的所有公司，不拆分跨公司行。
export function openingDecision(
  objectId: string,
  person: Partial<Person>,
  decision: string,
  note?: string,
) {
  const { groupId, snapshot } = person;
  if (!objectId || !groupId || !snapshot) invalid();
  const input = { objectId, groupId, snapshot, decision };
  if (decision === 'PASS') return input;
  if (!note?.trim()) invalid();
  return { ...input, returnReason: note.trim() };
}

// 回查使用申请、代次和实际核卡结论，不能仅凭待办消失放行。
export function cardResult(
  decision:
    | { generation?: number; reviewId?: string; state?: string }
    | undefined,
  target: { generation?: number; reviewId?: string },
  action: string,
) {
  if (
    !decision ||
    decision.reviewId !== target.reviewId ||
    decision.generation !== target.generation
  )
    return false;
  return decision.state === (action === 'RETURN' ? 'RETURNED' : 'PASSED');
}

// 同名核对和在职名单分别使用独立的字段集合。
const nameLabels: Record<string, string> = {
  name: 'employeeName',
  staffNo: 'staffNo',
  phone: 'phone',
  'identity.number': 'documentNo',
  storeName: 'store',
  positionName: 'position',
  status: 'status',
  date: 'date',
};

// 只有明确返回的本侧字段可进入核对列。
export function nameFields(values: Record<string, string> = {}) {
  return Object.fromEntries(
    Object.entries(values).flatMap(([key, value]) =>
      nameLabels[key] ? [[nameLabels[key], value]] : [],
    ),
  );
}

// 原工号、姓名和起止日期原样展示。公司和门店没有显示名时不回填编码。
export function oldFields(data: Partial<Old>) {
  return {
    employeeName: data.name,
    formerName: data.formerName,
    staffNo: data.number,
    company: data.companyName,
    store: data.storeName,
    first: data.from,
    last: data.until,
  };
}

// 新员工和已有档案分别从本次候选详情取值。
function nameSides(task: NameTask) {
  return [
    {
      title: 'newEmployee',
      fields: task.subjectFields,
      state: task.roster?.subjectPhotoState,
      key: 'subjectPhotoState',
    },
    {
      title: 'candidate',
      fields: task.candidateFields,
      state: task.roster?.candidatePhotoState,
      key: 'candidatePhotoState',
    },
  ];
}

// 照片状态仅随对应的资料栏展示，不用候选摘要补姓名。
export function nameColumns(task: NameTask) {
  return nameSides(task).flatMap(({ title, fields, state, key }) => {
    const values = nameFields(fields);
    if (!Object.values(values).some(Boolean)) return [];
    if (state) values[key] = state;
    return [{ title, values }];
  });
}
