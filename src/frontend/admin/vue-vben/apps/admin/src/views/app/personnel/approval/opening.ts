import type { Person } from './reviews';

// 名单核对按已授权的人组展示，每组共享同一份决定。
import type { PersonnelGroups } from '#/api';

import { openingDecision, openingFields } from './reviews';

type Roster = PersonnelGroups['roster'];
interface Choice {
  action: string; // 无误或退回
  note?: string; // 问题说明
}
export type GroupChoice = {
  done: boolean; // 只认明确成功回执
  groupId: string; // 同人整组
  requestId: string; // 当前决定的办理请求
  snapshot: string; // 受理依据
} & Choice;

// 任一授权入口均由服务端汇总全部门店，不能按入口再次筛选或重复请求。
export function listBatches(
  list: Roster['ListOpening'],
  objects: string[],
  query: Parameters<Roster['ListOpening']>[0],
) {
  const objectId = objects.find(Boolean);
  if (!objectId) throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  return list({ ...query, objectId });
}

// 仅保留获权列，按人分组，每家公司一行。
export function openingRows(people: Person[]) {
  return people.flatMap((person) => {
    const { groupId, snapshot, sameName } = person;
    if (!groupId || !snapshot)
      throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
    const lines = person.rows?.map((row) => openingFields(row.fields)) ?? [];
    return [{ groupId, snapshot, sameName, lines }];
  });
}

// 不把同人多公司计作多人，也不预设无误。
export function batchCounts(values: Choice[], total: number) {
  const passed = values.filter((row) => row.action === 'PASS').length;
  const problems = values.filter((row) => row.action === 'RETURN');
  const returned = problems.length;
  const checked = passed + returned;
  const ready =
    total > 0 && checked === total && problems.every((row) => row.note?.trim());
  return { checked, passed, returned, ready };
}

// 确认后逐组写入，遇到冲突或未知结果立即停止，不能跳过问题继续执行。
export async function submitGroups(
  write: Roster['ReviewOpening'],
  objectId: string,
  rows: GroupChoice[],
) {
  for (const row of rows) {
    if (row.done) continue;
    const input = openingDecision(objectId, row, row.action, row.note);
    const reply = await write({ ...input, requestId: row.requestId });
    // 只接受本组明确的通过或退回回执。
    const state = row.action === 'PASS' ? 'APPLIED' : 'RETURNED';
    if (reply.state !== state)
      throw Object.assign(new Error('PER_UNAVAILABLE'), { code: 503 });
    row.done = true;
  }
}

// 根据本页实际可见的公司行隐藏空列。
export function openingColumns(rows: ReturnType<typeof openingRows>) {
  const columns = [
    'employeeName',
    'staffNo',
    'documentNo',
    'company',
    'store',
    'position',
    'relation',
    'date',
    'status',
    'seat',
    'exemptReason',
    'bank',
    'bankNumber',
  ];
  return columns.filter((key) =>
    rows.some((row) => row.lines.some((line) => line[key])),
  );
}
