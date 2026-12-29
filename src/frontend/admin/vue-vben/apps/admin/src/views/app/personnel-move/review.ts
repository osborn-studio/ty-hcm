import type { Comparison } from '../personnel/approval/comparison';
import type { Ticket } from '../personnel/approval/desk';

// 图44工作台按当前待办领取对照，不从经办页面复制工资。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { target } from '../personnel/approval/desk';
import { amount } from '../personnel/approval/registry';
import { groupUnit } from '../personnel-entry/issue';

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

// 单位翻译后显示，不能推测口径变化后的币种。
function money(
  value: string | undefined,
  currency: string | undefined,
  unit: string | undefined,
  t: Label,
) {
  const key = groupUnit({ unit });
  return amount(value, currency, key ? t(key) : undefined);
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
      before: money(pay.before, pay.currency, pay.unit, t),
      after: money(pay.after, pay.afterCurrency, pay.afterUnit, t),
    });
  return rows;
}
