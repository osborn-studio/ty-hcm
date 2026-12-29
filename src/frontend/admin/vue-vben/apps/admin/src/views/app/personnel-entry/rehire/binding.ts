// 原档读取仅消费当前花名册快照，不用姓名或工号匹配。
import type { DailyQuery } from '../../personnel/roster-daily';
import type { Old } from './rehire';

import type { PersonnelGroups } from '#/api';

import { selectedDetail } from '../../personnel/detail/model';
import { formerProfile } from './rehire';

type Api = Pick<PersonnelGroups['roster'], 'DetailDaily' | 'ListDaily'>;
export type Former = Awaited<ReturnType<typeof readFormer>>;

// 如查询的是历史日期，证件有效期仍以当前公司业务日判断。
export async function readFormer(
  api: Api,
  query?: DailyQuery,
  paging?: { page: number; size: number },
) {
  if (!query?.key || !query.snapshot)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const [data, today] = await Promise.all([
    api.DetailDaily(query),
    api.ListDaily({ page: 1, size: 20, ...paging, tab: 'EXITED' }),
  ]);
  const row = selectedDetail(query, data);
  return {
    ...formerProfile(row, today.day ?? ''),
    employmentNo: row.employmentNo,
  };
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

// 正式发单、账号预查、保存和重进草稿均保留同一个原工作。
export function sourceBinding(current?: string, saved?: object) {
  const previous =
    saved && 'rehireEmploymentNo' in saved
      ? saved.rehireEmploymentNo
      : undefined;
  if (previous && current && previous !== current)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const rehireEmploymentNo =
    current || (typeof previous === 'string' ? previous : undefined);
  return rehireEmploymentNo ? { rehireEmploymentNo } : {};
}

// 原经办只能按核准或退回版读取对应发单内容。
export async function resumeProof(
  view: PersonnelGroups['entry']['ViewOldStaff'],
  row: Old,
) {
  const { revisionId, version: expectedVersion, state } = row;
  if (
    !revisionId ||
    !expectedVersion ||
    !(state === 'PASS' || state === 'RETURNED')
  )
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const request = { revisionId, expectedVersion, issueOnly: true };
  const result: Old = await view(request);
  if (
    !result.issue ||
    result.version !== expectedVersion ||
    result.revisionId !== revisionId ||
    result.state !== state
  )
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return { ...row, issue: result.issue };
}

// 返聘绑定结论来自原档核验，不能把查无登录名直接当成新账号。
export function accountAction(result: { binding?: string; state?: string }) {
  if (result.binding === 'CREATE' && result.state === 'NONE') return 'create';
  if (result.binding !== 'REUSE') return;
  if (result.state === 'DISABLED') return 'restore';
  if (result.state === 'EXISTING') return 'reuse';
}
