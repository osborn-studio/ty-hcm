import type { DailyRow } from '../personnel/roster-daily';
import type { Post as Option } from '../personnel-entry/issue';
import type { Kind } from './list';
import type { Group, Post } from './rules';

// 图42至43只按所选类型组装申请，保存和送审使用同一份内容。
import type { PersonnelGroups } from '#/api';

import { choices, kindsFor } from './list';
import { amountFor, datesFor, payRule, supportConflict } from './rules';

// 未返回定位时禁止代填其他编号或版本。
export type Employee = {
  actionObjects?: Record<string, string>; // 本次可办范围
  employmentVersion?: string; // 原工作版本
  posts?: Post[]; // 当前岗位
} & Omit<DailyRow, 'posts'>;
export type Position = Option; // 仅使用已授权的候选岗位
export interface Draft {
  restored?: boolean; // 初次读稿时重新核对候选
  employee: Employee; // 当次员工
  kind: Kind; // 异动类别
  today: string; // 公司当日
  day: string; // 生效日或末日
  reason: string; // 办理原因
  company?: string; // 目标公司
  store?: string; // 目标门店
  targetObjectId?: string; // 目标办理依据
  post?: Position; // 选定岗位
  group?: Group; // 选定工资组
  relation?: string; // 新用工类型
  amount?: string; // 原文金额
  occupy?: boolean; // 是否占编制
  exemptReason?: string; // 本次免占说明
  exemptSegments?: string[]; // 经办选定的免占岗位
  lastDay?: string; // 新支援或兼岗末日
  segmentNo?: string; // 即将结束的工作
}

type Move = PersonnelGroups['move'];
export interface Intent {
  move?: { promotion?: boolean } & Parameters<Move['CreatePersonnelMove']>[0]; // 转正、调动、晋升或调薪
  assignment?: Parameters<Move['CreatePersonnelAssignment']>[0]; // 支援或兼岗
  assignmentEnd?: Parameters<Move['CreatePersonnelAssignmentEnd']>[0]; // 提前结束
  relation?: {
    amount?: string; // 变更工资口径的新金额
    payGroup?: string; // 用工变更时的工资组
    payPolicyKey?: string; // 计薪政策
  } & Parameters<Move['CreatePersonnelRelation']>[0];
}

// 按雇佣和当前业务定位。
function origin(d: Draft) {
  const {
    employmentNo,
    employmentVersion: expectedVersion,
    actionObjects,
  } = d.employee;
  const objectId = actionObjects?.[choices[d.kind][0]];
  return { employmentNo, expectedVersion, objectId, reason: d.reason.trim() };
}

// 返回有效原岗，不能用主岗代替兼岗。
export function currentPost(d: Draft) {
  const kind = d.kind === 'END_PART' ? 'PART_TIME' : 'SECONDMENT';
  return d.employee.posts?.find(
    (p) => p.kind === kind && p.segmentNo === d.segmentNo,
  );
}

// 限定列明的劳务免占情况。
function seatIssue(d: Draft) {
  if (d.kind === 'RELATION') return relationIssue(d);
  return postIssue(d);
}

// 用工变更时按新类型核查免占资格。
function relationIssue(d: Draft) {
  if (!d.relation || d.relation === d.employee.fields?.relation)
    return 'chooseType';
  if (
    d.exemptSegments?.length &&
    (d.relation !== 'LABOR' || !d.exemptReason?.trim())
  )
    return 'exemption';
}

// 调岗和兼岗只能选择该岗允许的占用方式。
function postIssue(d: Draft) {
  if (!['GRADE', 'PART_TIME', 'TRANSFER'].includes(d.kind)) return;
  if (d.occupy === undefined) return 'required';
  if (
    !d.occupy &&
    (d.employee.fields?.relation !== 'LABOR' ||
      !d.post?.canExempt ||
      !d.exemptReason?.trim())
  )
    return 'exemption';
}

// 新增岗位或结束期间需要的依据分别核对。
function assignmentIssue(d: Draft) {
  if (['END_PART', 'END_SUPPORT'].includes(d.kind)) {
    const post = currentPost(d);
    if (!post || !d.segmentNo) return 'choosePost';
    return datesFor(post, d.day, d.today, d.employee.fields?.lastDay);
  }
  if (!['GRADE', 'PART_TIME', 'SECONDMENT', 'TRANSFER'].includes(d.kind))
    return;
  if (!d.post?.department || !d.post.position || !d.company || !d.store)
    return 'choosePost';
  if (!d.targetObjectId) return 'invalid';
  if (d.kind === 'SECONDMENT' && (!d.lastDay || !primary(d))) return 'required';
  if (
    ['PART_TIME', 'SECONDMENT'].includes(d.kind) &&
    d.lastDay &&
    d.lastDay < d.day
  )
    return 'range';
}

// 切换类型后不会将原金额带到其他命令。
function payIssue(d: Draft) {
  const change = ['RELATION', 'TRANSFER'].includes(d.kind);
  if (change && (!d.group?.group || !d.group.unit || !d.group.currency))
    return 'chooseGroup';
  const pay = payRule(d.kind, d.employee, change ? d.group : undefined);
  if (pay.required && !pay.visible) return 'invalid';
  try {
    amountFor(pay, d.amount);
  } catch {
    return 'amountInvalid';
  }
}

// 业务字段有效才会创建草稿。日期冲突可以暂存，不能送审。
export function validate(d: Draft) {
  const src = origin(d);
  if (!d.day || !src.reason) return 'required';
  if (
    !src.employmentNo ||
    !src.expectedVersion ||
    !src.objectId ||
    !kindsFor(d.employee).includes(d.kind)
  )
    return 'invalid';
  return seatIssue(d) ?? assignmentIssue(d) ?? payIssue(d);
}

// 只在涉及派出岗位时拦截。
export function conflict(d: Draft) {
  return supportConflict(d.employee.posts ?? [], d.kind, d.day, d.segmentNo);
}

// 支援期间保留原主岗。
function primary(d: Draft) {
  return d.employee.posts?.find((p) => p.kind === 'PRIMARY')?.segmentNo;
}

// 仅在使用新工资组时携带相应政策。
function payFields(d: Draft) {
  const change = ['RELATION', 'TRANSFER'].includes(d.kind);
  // 同公司沿用原工资组只变更岗位，避免另发工资组合变更。
  const current = d.employee.fields;
  const sameGroup =
    d.company === current?.company && d.group?.group === current?.payGroup;
  const policy = change && !sameGroup ? d.group?.policyKey : undefined;
  return {
    ...amountFor(
      payRule(d.kind, d.employee, change ? d.group : undefined),
      d.amount,
    ),
    ...(policy && { payPolicyKey: policy }),
  };
}

// 晋升同时换岗按调动契约办理，原工资组不变。
function target(d: Draft) {
  const fields = d.employee.fields;
  const payGroup = d.kind === 'GRADE' ? fields?.payGroup : d.group?.group;
  return {
    company: d.company,
    departmentId: d.post?.department,
    position: d.post?.position,
    objectId: d.targetObjectId,
    grade: undefined,
    relation: fields?.relation,
    payGroup,
    transferType: d.company === fields?.company ? 'INTERNAL' : 'CROSS_COMPANY',
    occupy: d.occupy,
    exemptReason: d.occupy ? undefined : d.exemptReason?.trim(),
  };
}

// 支援不另占编制，新增兼岗由服务端计量。
function assignment(d: Draft) {
  const data = {
    ...origin(d),
    kind: d.kind,
    effectiveOn: d.day,
    lastDay: d.lastDay || undefined,
    departmentId: d.post?.department,
    positionKey: d.post?.position,
    targetObjectId: d.targetObjectId,
    payGroup: d.employee.fields?.payGroup,
  };
  if (d.kind === 'SECONDMENT') return { ...data, parentSegment: primary(d) };
  return {
    ...data,
    occupy: d.occupy,
    exemptReason: d.occupy ? undefined : d.exemptReason?.trim(),
  };
}

// 明确列出获准免占的岗位，其他全部按占用办理。
function relation(d: Draft) {
  const occupy = !d.exemptSegments?.length;
  return {
    ...origin(d),
    effectiveOn: d.day,
    relation: d.relation,
    occupy,
    ...(d.group?.group !== d.employee.fields?.payGroup && {
      payGroup: d.group?.group,
      ...payFields(d),
    }),
    ...(!occupy && {
      exemptReason: d.exemptReason?.trim(),
      exemptSegments: d.exemptSegments,
    }),
  };
}

// 每次恰好生成一个业务意图。
export function build(d: Draft): Intent {
  if (validate(d)) throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  if (d.kind === 'RELATION') return { relation: relation(d) };
  if (d.kind === 'SECONDMENT' || d.kind === 'PART_TIME')
    return { assignment: assignment(d) };
  if (d.kind === 'END_PART' || d.kind === 'END_SUPPORT') {
    return {
      assignmentEnd: { ...origin(d), lastDay: d.day, segmentNo: d.segmentNo },
    };
  }
  return moveIntent(d);
}

// 晋升同样需要目标岗，由单独的标记保留业务含义。
function moveIntent(d: Draft): Intent {
  const move = { ...origin(d), effectiveOn: d.day, ...payFields(d) };
  if (d.kind === 'GRADE' || d.kind === 'TRANSFER')
    return {
      move: {
        ...move,
        kind: 'TRANSFER',
        ...(d.kind === 'GRADE' && { promotion: true }),
        target: target(d),
      },
    };
  return { move: { ...move, kind: d.kind } };
}
