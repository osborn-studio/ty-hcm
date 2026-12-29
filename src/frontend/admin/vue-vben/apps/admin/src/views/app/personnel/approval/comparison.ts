// 审批页对照仅从已授权列取值。
import type { PersonnelGroups, PersonnelResult } from '#/api';

export type CompareReply = PersonnelResult<
  PersonnelGroups['approval']['ReadPersonnelPageCompare']
>;
export type Comparison = Partial<NonNullable<CompareReply['comparison']>>;
type Post = Partial<NonNullable<Comparison['posts']>[number]>;

// 核验结论只取当代的附件和核卡结果。
export function entryChecks(detail: Comparison) {
  return {
    bankVerified: detail.cardCheck === '已核验',
    registration: detail.checks?.registration,
    materials: detail.checks?.materials,
    numberCheck: detail.numberCheck,
  };
}

// 按岗保留重叠期间和编制增减，不将内部定位传给视图。
export function postFields(post: Post) {
  const { store, position, first, last, originalLast, proposedLast, change } =
    post;
  const { capacity, used, held, available, shortage } = post;
  return {
    store,
    position,
    first,
    last,
    originalLast,
    proposedLast,
    change,
    capacity,
    used,
    held,
    available,
    shortage,
  };
}
