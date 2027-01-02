// 接口同时存在中文名称和枚举，均按字段查本地语言包。
import { $t } from '@vben/locales';

import zh from '../../locales/langs/zh-CN/personnel.json';

const labels = {
  // 按字段区分同名值
  progress: {
    DRAFT: 'progress_DRAFT',
    SUBMIT: 'progress_SUBMIT',
    FILL: 'progress_FILL',
    SUPPLEMENT: 'progress_SUPPLEMENT',
    VERIFY: 'progress_VERIFY',
    PENDING: 'progress_PENDING',
    RETURNED: 'progress_RETURNED',
    APPROVED: 'progress_APPROVED',
    WITHDRAWN: 'progress_WITHDRAWN',
    // 其他服务端状态
    BLOCKED: 'progress_BLOCKED',
    ARRIVAL: 'progress_ARRIVAL',
    ARRIVAL_LOCKED: 'progress_ARRIVAL_LOCKED',
    ARRIVAL_PLAN: 'progress_ARRIVAL_PLAN',
    REPORTED: 'progress_REPORTED',
    DATE_PENDING: 'progress_DATE_PENDING',
    DATE_FAILED: 'progress_DATE_FAILED',
    CHECKING: 'progress_CHECKING',
    FAILED: 'progress_FAILED',
    APPLIED: 'progress_APPLIED',
    // 其他服务端状态
    READY: 'progress_READY',
    LEAVING: 'progress_LEAVING',
    EXITED: 'progress_EXITED',
    ENTERED: 'progress_ENTERED',
    CANCELLED: 'progress_CANCELLED',
    TERMINATED: 'progress_TERMINATED',
    CONFIRMED: 'progress_CONFIRMED',
    UNCONFIRMED: 'progress_UNCONFIRMED',
    DISPUTED: 'progress_DISPUTED',
    WITNESSED: 'progress_WITNESSED',
    // 其他服务端状态
    CORRECTED: 'progress_CORRECTED',
    UPHELD: 'progress_UPHELD',
    COMPLETED: 'progress_COMPLETED',
    WAIT_EMPLOYEE: 'progress_WAIT_EMPLOYEE',
    WAIT_HR: 'progress_WAIT_HR',
  },
  // 按字段区分同名值
  matter: {
    ENTRY: 'matter_ENTRY',
    REENTRY: 'matter_REENTRY',
    ENTRY_DATE: 'matter_ENTRY_DATE',
    ENTRY_EXEC: 'matter_ENTRY_EXEC',
    ENTRY_RESUME: 'matter_ENTRY_RESUME',
    ENTRY_CLOSE: 'matter_ENTRY_CLOSE',
    MOVE: 'matter_MOVE',
    EXIT: 'matter_EXIT',
    EXIT_DATE: 'matter_EXIT_DATE',
    // 其他服务端状态
    EXIT_CANCEL: 'matter_EXIT_CANCEL',
    EXIT_REPLACE: 'matter_EXIT_REPLACE',
    EXIT_CORRECT: 'matter_EXIT_CORRECT',
    EXIT_CONFIRM: 'matter_EXIT_CONFIRM',
    RESTORE: 'matter_RESTORE',
    PROFILE: 'matter_PROFILE',
    NAME: 'matter_NAME',
    IDENTITY: 'matter_IDENTITY',
    CARD: 'matter_CARD',
    NAME_REVIEW: 'matter_NAME_REVIEW',
    // 其他服务端状态
    MERGE: 'matter_MERGE',
    UNMERGE: 'matter_UNMERGE',
    OLD_STAFF: 'matter_OLD_STAFF',
    OPENING: 'matter_OPENING',
  },
  // 按字段区分同名值
  move: {
    PROBATION: 'move_PROBATION',
    STATUS: 'move_PROBATION',
    TRANSFER: 'move_TRANSFER',
    MOVE: 'move_TRANSFER',
    PROMOTE: 'move_PROMOTE',
    GRADE: 'move_PROMOTE',
    PAY: 'move_PAY',
    PAY_BASIS: 'move_PAY',
    SUPPORT: 'move_SUPPORT',
    // 其他服务端状态
    SECONDMENT: 'move_SUPPORT',
    ADD_PART: 'move_ADD_PART',
    PART_TIME: 'move_ADD_PART',
    END_PART: 'move_END_PART',
    END_SUPPORT: 'move_END_SUPPORT',
    TYPE: 'move_TYPE',
    RELATION: 'move_TYPE',
  },
  // 按字段区分同名值
  status: {
    PROBATION: 'status_PROBATION',
    REGULAR: 'status_REGULAR',
    ACTIVE: 'status_ACTIVE',
    PENDING: 'status_PENDING',
    EXITED: 'status_EXITED',
  },
  // 按字段区分同名值
  relation: {
    FULL_TIME: 'relation_FULL_TIME',
    FULL: 'relation_FULL_TIME',
    PART_TIME: 'relation_PART_TIME',
    PART: 'relation_PART_TIME',
    兼职: 'relation_PART_TIME',
    INTERN: 'relation_INTERN',
    LABOR: 'relation_LABOR',
  },
  // 按字段区分同名值
  exitReason: {
    PERSONAL: 'exitReason_PERSONAL',
    CONTRACT_END: 'exitReason_CONTRACT_END',
    INTERNSHIP_END: 'exitReason_INTERNSHIP_END',
    DISMISSAL: 'exitReason_DISMISSAL',
    OTHER: 'exitReason_OTHER',
  },
  // 按字段区分同名值
  handover: {
    CLOSED: 'handover_CLOSED',
    CONFIRMED: 'handover_CLOSED',
    DONE: 'handover_CLOSED',
    PENDING: 'handover_PENDING',
    CHECKING: 'handover_CHECKING',
    MANUAL: 'handover_MANUAL',
    NOT_APPLICABLE: 'handover_NOT_APPLICABLE',
    UNKNOWN: 'handover_UNKNOWN',
    ACCEPTED: 'handover_ACCEPTED',
    // 其他服务端状态
    REJECTED: 'handover_REJECTED',
    UNRESOLVED: 'handover_UNRESOLVED',
    NOT_RECEIVED: 'handover_NOT_RECEIVED',
  },
  // 按字段区分同名值
  item: {
    SCHEDULE: 'item_SCHEDULE',
    LEAVE: 'item_LEAVE',
    BALANCE: 'item_BALANCE',
    EXPENSE: 'item_EXPENSE',
    DISPUTE: 'item_DISPUTE',
    SECONDMENT: 'item_SECONDMENT',
    // 交接任务沿用 PAY，离职申请中对应 SETTLEMENT。
    PAY: 'item_SETTLEMENT',
    SETTLEMENT: 'item_SETTLEMENT',
    ADJUST: 'item_ADJUST',
    PAID: 'item_PAID',
  },
  // 按字段区分同名值
  action: {
    // 审批对照按本单事件列办理历史，不把动作编码当作姓名。
    SUSPEND: 'action_SUSPEND',
    BLOCK: 'action_BLOCK',
    RESTORE: 'action_RESTORE',
    DISPATCH: 'action_DISPATCH',
    CHECK: 'action_CHECK',
    EXCEPTION_RETURN: 'action_EXCEPTION_RETURN',
    RESCHEDULE: 'action_RESCHEDULE',
    CANCEL_EXIT: 'action_CANCEL_EXIT',
    RESTORE_EXIT: 'action_RESTORE_EXIT',
    RESCHEDULE_EXIT: 'action_RESCHEDULE_EXIT',
    SUBMIT: 'action_SUBMIT',
    APPROVE: 'action_APPROVE',
    APPROVED: 'action_APPROVE',
    RETURN: 'action_RETURN',
    RETURNED: 'action_RETURN',
    WITHDRAW: 'action_WITHDRAW',
    CANCEL: 'action_CANCEL',
    APPLY: 'action_APPLY',
    VERIFY: 'action_VERIFY',
    // 其他服务端状态
    CONFIRM_EXIT: 'action_CONFIRM_EXIT',
    TERMINATE: 'action_TERMINATE',
    REASSIGN: 'action_REASSIGN',
    LOOKUP: 'action_LOOKUP',
    ARRIVED: 'action_ARRIVED',
    VIEW: 'action_VIEW',
    EDIT: 'action_EDIT',
    DELETE: 'action_DELETE',
  },
  // 步骤
  step: {
    ISSUE: 'step_ISSUE',
    FILL: 'step_FILL',
    VERIFY: 'step_VERIFY',
    APPROVE: 'step_APPROVE',
    ARRIVE: 'step_ARRIVE',
    JOIN: 'step_JOIN',
  },
} as const;
export type PersonnelLabelGroup = keyof typeof labels;

// 三类单据对同一进度分别使用具体的业务术语。
function labelKey(group: PersonnelLabelGroup, value: string) {
  const rows = labels[group];
  if (Object.hasOwn(rows, value))
    return rows[value as keyof typeof rows] as keyof typeof zh;
  return (Object.values(rows) as (keyof typeof zh)[]).find(
    (key) => zh[key] === value,
  );
}

// 未知值只记录字段分类，禁止写入接口原文。
export function personnelLabel(group: PersonnelLabelGroup, value: string) {
  // 入职办理记录已有中文动作，作为普通文本保留后台原文。
  if (group === 'action' && /\p{Script=Han}/u.test(value)) return value;
  const key = labelKey(group, value);
  if (key) return $t(`personnel.${key}`);
  console.warn('[人事] 名称未设置', group);
  return $t('personnel.unset');
}

// 进度用色沿用第三版线稿，只有紫色改为靛蓝：紫色只用来表示 AI。
export function personnelTone(group: PersonnelLabelGroup, value: string) {
  const key = labelKey(group, value) ?? '';
  if (/_(?:FAILED|RETURNED|BLOCKED|DISPUTED|DATE_FAILED)$/.test(key))
    return 'red';
  if (
    /_(?:FILL|SUPPLEMENT|READY|LEAVING|EXIT|PAY)$/.test(key) ||
    key === 'status_PROBATION'
  )
    return 'orange';
  if (/_(?:ARRIVAL|MOVE|SUPPORT|PROMOTE)$/.test(key)) return 'geekblue';
  // 已办成和正式在职统一使用绿色。
  if (
    /_(?:APPLIED|ENTERED|COMPLETED|REGULAR|CLOSED)$/.test(key) ||
    key === 'move_PROBATION'
  )
    return 'green';
  if (/_(?:VERIFY|NAME_REVIEW|MERGE|ADD_PART)$/.test(key)) return 'cyan';
  if (/_(?:ENTRY|PENDING|TRANSFER|APPROVED)$/.test(key)) return 'blue';
  return 'default';
}
