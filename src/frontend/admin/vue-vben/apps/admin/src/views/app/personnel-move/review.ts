import type { Comparison } from '../personnel/approval/comparison';
import type { Ticket } from '../personnel/approval/desk';

// 图44工作台按当前待办领取对照，不从经办页面复制工资。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { target } from '../personnel/approval/desk';
import { amount } from '../personnel/approval/registry';

type Read = PersonnelGroups['approval']['ReadPersonnelPageCompare'];
type ReadPay = PersonnelGroups['move']['ReadPersonnelMovePay'];
export type Pay = Partial<PersonnelResult<ReadPay>>;
type Label = (key: string) => string;

// 有独立授权的调薪审批要求前后两边同时回读。
export async function review(
  row: ({ revisionId: string } & ReturnType<typeof target>) | Ticket,
  read: Read,
  readPay: ReadPay,
) {
  const request = 'expectedVersion' in row ? row : target(row);
  const reply = await read(request);
  if (!reply.comparison?.payComparison) return { reply };
  const pay = await readPay({
    caseId: request.caseId,
    requestId: crypto.randomUUID(),
  });
  if (!pay.before || !pay.after)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return { reply, pay };
}

// 冲突编号只用来关联授权的业务摘要，未下发摘要仍须阻止送审。
export function conflictMessages(detail: Comparison, missing: string) {
  return (detail.conflicts ?? []).map(
    (id) => detail.checks?.[`conflict.${id}`]?.trim() || missing,
  );
}

// 仅展示可读的业务项目。
const fields = [
  'company',
  'department',
  'store',
  'position',
  'worksite',
  'relation',
  'payGroup',
  'status',
  'grade',
  'exemptReason',
];
// 单边缺值不回填。
export function comparisonRows(
  detail: Comparison,
  pay: Pay | undefined,
  t: Label,
) {
  const rows = fields
    .map((key) => ({
      label: t(key),
      before: detail.before?.[key],
      after: detail.after?.[key],
    }))
    .filter((row) => row.before || row.after);
  if (detail.payComparison && pay)
    rows.push({
      label: t('salary'),
      before: amount(pay.before, pay.currency, pay.unit),
      after: amount(pay.after, pay.afterCurrency, pay.afterUnit),
    });
  return rows;
}
