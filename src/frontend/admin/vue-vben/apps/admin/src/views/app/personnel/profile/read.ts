// 从名册当前工作进入资料或合拆窗口，只消费一次原始查询。
import type { DailyQuery } from '../roster-daily';

import { selectedDetail } from '../detail/model';
import { takeDaily } from '../roster-context';

// 刷新、切换或错人时不能改成用人员号直接查询。
export async function readEntry(
  kind: string,
  key: string,
  read: (query: DailyQuery) => Promise<Parameters<typeof selectedDetail>[1]>,
) {
  const query = takeDaily(kind, key);
  if (!query) throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const reload = async () => selectedDetail(query, await read(query));
  return { row: await reload(), reload };
}
