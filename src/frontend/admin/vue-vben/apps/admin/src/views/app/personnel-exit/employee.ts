// 图46只取获权的姓名、工号和工作，不传证件等个人资料。
import type { DailyQuery, DailyRow } from '../personnel/roster-daily';
import type { Employee } from './issue';

import { selectedDetail } from '../personnel/detail/model';

type Read = (
  query: DailyQuery,
) => Promise<{ items?: DailyRow[]; reset?: boolean; snapshot?: string }>;

// 花名册进入时只能使用原始查询。普通选人也必须重验原快照。
export async function initialEmployee(
  key: string,
  take: (kind: string, key: string) => DailyQuery | undefined,
  read: Read,
) {
  const query = take('exit', key);
  if (!query || query.key !== key)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const row = selectedDetail(query, await read(query));
  if (!row.actions?.includes('exit'))
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return row;
}

// 同名和多家公司时按授权可见信息区分。
export function employeeLabel(row: Employee) {
  return [
    row.fields?.name,
    row.fields?.staffNo,
    row.names?.store,
    row.names?.company,
  ]
    .filter(Boolean)
    .join(' · ');
}

// 不使用编号填补缺失名称。
export function visibleJob(row: Employee) {
  return ['company', 'store', 'position', 'relation', 'status', 'date'].flatMap(
    (key) => {
      const value = key === 'date' ? row.fields?.date : row.names?.[key];
      return value ? [{ key, value }] : [];
    },
  );
}

// 首次建稿冲突仅回读已消费的原查询，不重新借用入口，也不按同名换人。
export async function latestEmployee(
  employee: Employee,
  query: DailyQuery,
  read: Read,
) {
  const row = await initialEmployee(employee.key ?? '', () => query, read);
  if (!employee.employmentNo || row.employmentNo !== employee.employmentNo)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return row;
}
