// 原抽屉保留有效快照时不必离开名册。
import type { DailyRow } from '../roster-daily';

import { fieldsFor } from './change';

// 根据原详情给出的动作进入，不用资料内容反推权限。
export function localEntry(kind: string, row: DailyRow) {
  if (kind !== 'phone' && kind !== 'card' && kind !== 'identity') return;
  if (row.personId && fieldsFor(row.actions ?? [], kind).length > 0)
    return kind;
}
