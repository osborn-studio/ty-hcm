// 「查看」沿用打开详情时的同一组定位，后端先留记录再返回这一项。
import type { DailyQuery, DailyRow } from '../roster-daily';

import type { PersonnelGroups } from '#/api';

type Roster = PersonnelGroups['roster'];

// 一次只看一项，返回的不是所选项目时按没有内容处理。
export async function revealDaily(
  roster: Pick<Roster, 'RevealDaily'>,
  query: DailyQuery,
  item: string,
) {
  const target = query as NonNullable<DailyRow['noteTarget']>;
  const reply = await roster.RevealDaily({ target, item });
  return reply.item === item ? (reply.value ?? '') : '';
}

// 版本请求不传搜索条件、日期或任何个人资料。
export async function accessVersion(
  roster: Pick<Roster, 'DetailDaily'>,
  { key, snapshot }: DailyQuery,
) {
  const reply = await roster.DetailDaily({ key, snapshot, accessOnly: true });
  return reply.accessVersion;
}

// 异动选中的员工只能查看变动前工资，显示期间自己核对权限。
export function salaryReader(
  roster: Pick<Roster, 'DetailDaily' | 'RevealDaily'>,
  query: DailyQuery,
  version?: string,
) {
  const check = () => accessVersion(roster, query);
  return {
    guard: { version, check },
    read: () => revealDaily(roster, query, 'salary'),
  };
}
