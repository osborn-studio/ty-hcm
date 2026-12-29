// 原档读取仅消费当前花名册快照，不用姓名或工号匹配。
import type { DailyQuery } from '../../personnel/roster-daily';
import type { PersonnelGroups } from '#/api';

import { selectedDetail } from '../../personnel/detail/model';
import { formerProfile } from './rehire';

type Api = Pick<PersonnelGroups['roster'], 'DetailDaily' | 'ListDaily'>;
export type Former = Awaited<ReturnType<typeof readFormer>>;

// 如查询的是历史日期，证件有效期仍以当前公司业务日判断。
export async function readFormer(
  api: Api,
  query?: DailyQuery,
  paging = { page: 1, size: 20 },
) {
  if (!query?.key || !query.snapshot)
    throw Object.assign(new Error(), { code: 409 });
  const [data, today] = await Promise.all([
    api.DetailDaily(query),
    api.ListDaily({ ...paging, tab: 'EXITED' }),
  ]);
  const row = selectedDetail(query, data);
  return formerProfile(row, today.day ?? '');
}

// 已停用账号必须有核准登记，普通账号须本人归属明确。
export function verifiedBinding(
  state: string,
  registration: string,
  selected: boolean,
) {
  if (!registration || !selected) return;
  if (state === 'EXISTING' || state === 'DISABLED') return registration;
}
