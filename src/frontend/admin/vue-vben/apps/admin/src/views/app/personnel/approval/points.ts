// 审批面板先给要点：哪些项目放最前，哪些没有权限，哪些真的变了。
import type { Comparison } from './comparison';
import type { Entry, Ticket } from './desk';

import { changes, entryChecks, exemption } from './comparison';
import { entryFields } from './desk';
import { workFields } from './registry';

type Change = ReturnType<typeof changes>[number];
export type Side = 'after' | 'before';

// 门店和工资是发起时的必填项，有权查看时一定要列出。
const required = ['store', 'salary'];

/** 去哪家店、什么岗位、哪天到岗、多少工资。安排里没有单独授权时，用待办列表已经给出的同一项。 */
export function entryOffer(entry: Entry, row: Ticket) {
  const { store, position, date, salary } = workFields(entry);
  return {
    store: store ?? row.storeName,
    position: position ?? row.positionName,
    date: date ?? row.effectiveOn,
    salary,
  };
}

/** 核验结果，和人、岗位、工资一起放在最前。 */
export function entryResults(entry: Entry, detail: Comparison) {
  const checks = entryChecks(detail);
  const { bankVerified } = entryFields(entry);
  return { ...checks, bankVerified: bankVerified || checks.bankVerified };
}

/** 要点以外的用工安排，同一项不重复出现。 */
export function entryWork(entry: Entry) {
  const work = workFields(entry);
  return Object.fromEntries(
    Object.entries(work).filter(
      ([key]) => !['date', 'position', 'salary', 'store'].includes(key),
    ),
  );
}

/** 编制占用和不占编制的依据。 */
export function entrySeat(entry: Entry, detail: Comparison) {
  const { seat, balance, exemptReason } = entry.arrangement ?? {};
  return { seat, balance, exemptReason: exemption(detail, exemptReason) };
}

/** 本人资料里要点没有列过的项目。 */
export function entryPerson(entry: Entry) {
  const person = entryFields(entry);
  return { ...person, employeeName: undefined, bankVerified: undefined };
}

/**
 * 分清没有权限和没有填写。
 * 服务器按项授权：能看门店就一定带工作地点，能看工资就一定带计薪单位和币种。
 * 安排已经返回却没有这一项，待办列表也没有给出，就是没有权限。
 * 整份安排都没有时分不清，两个名单都为空。
 */
export function entryAccess(entry: Entry, row: Ticket) {
  const arrangement = entry.arrangement ?? {};
  if (Object.keys(arrangement).length === 0) return { always: [], denied: [] };
  const allowed: Record<string, boolean> = {
    store: 'worksite' in arrangement || Boolean(row.storeName),
    salary: 'unit' in arrangement || 'currency' in arrangement,
  };
  return {
    always: required.filter((key) => allowed[key]),
    denied: required.filter((key) => !allowed[key]),
  };
}

// 岗位安排在两家店分别授权，有权时即使没有值也会带上这一项。
const arranged = [
  'company',
  'department',
  'payGroup',
  'position',
  'relation',
  'store',
];

/** 两侧都给了安排、只有这一侧少了这一项，才能判断是这一侧没有权限。 */
export function withheld(detail: Comparison, key: string, side: Side) {
  const other = side === 'after' ? detail.before : detail.after;
  const own = detail[side];
  if (!arranged.includes(key) || !own || !other) return false;
  // 这一侧一项安排都没有时，可能只是本次不涉及岗位。
  if (!arranged.some((name) => name in own)) return false;
  return key in other && !(key in own);
}

/** 分开真正要改的和不变的。原离职原因只随原单带回，不算改动。 */
export function splitChanges<T extends Change>(rows: T[]) {
  const same = (row: T) =>
    row.before === row.after || (row.key === 'exitReason' && !row.after);
  return {
    changed: rows.filter((row) => !same(row)),
    kept: rows.filter((row) => same(row)),
  };
}
