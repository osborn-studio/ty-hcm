// 角色办理仅对已获准的单一对象预填。资料、业务权限及预约分别判定。
import type { Row } from '../../../directory/model';
import type { AllocationDraft } from './user-scope';

import { objects } from '#/views/hcm/allocations/scope-form';

// 与服务端组织范围使用相同稳定主键和类别。别名、编码和名称不参与匹配。
function category(kind?: string) {
  if (['BRAND', 'COMPANY', 'SINGLE'].includes(kind ?? '')) return 'COMPANY';
  return ['DEPARTMENT', 'GROUP', 'STORE'].includes(kind ?? '')
    ? kind
    : undefined;
}

export function prefill(draft: AllocationDraft, origin?: Row) {
  const kind = category(origin?.history?.kind);
  if (
    !origin?.id ||
    !kind ||
    origin.status !== 'ON' ||
    draft.action !== 'ASSIGN' ||
    draft.view.assigned ||
    !draft.view.userId ||
    hasScope(draft)
  )
    return false;
  const candidates = (draft.view.items ?? []).flatMap((item, index) =>
    objects(item, false)
      .filter((obj) => obj.kind === kind && obj.key === String(origin.id))
      .map((obj) => ({ id: obj.id, index })),
  );
  const first = candidates[0];
  if (candidates.length !== 1 || !first?.id) return false;
  const target = draft.groups[first.index];
  if (!target) return false;
  target.ids = [first.id];
  return true;
}

// 原有分配清空时只能走明确撤回入口，空白选择不能误授权。
export function hasScope(draft: AllocationDraft) {
  return draft.groups.some((group) => group.ids.length > 0);
}

// 仅计算已选事项的共同截止时间；交集无效时不得提供快捷选择。
export function endLimit(draft: AllocationDraft) {
  let end = Number.POSITIVE_INFINITY;
  for (const [index, group] of draft.groups.entries()) {
    if (group.ids.length === 0) continue;
    const item = draft.view.items?.[index];
    if (
      !item?.usable ||
      item.id !== group.id ||
      !item.until ||
      group.ids.some((id) => !objects(item, false).some((obj) => obj.id === id))
    )
      return;
    end = Math.min(end, Date.parse(item.until));
  }
  const start = draft.from ? Date.parse(draft.from) : Date.now();
  if (Number.isFinite(end) && end > start) return end;
}

// 服务器时间用于首次回读，旧版响应没有核定时间时按本机时刻展示。
export function periodState(
  row: { from?: string; revokedAt?: string; until?: string },
  at?: string,
) {
  const now = at ? Date.parse(at) : Date.now();
  if (row.revokedAt && Date.parse(row.revokedAt) <= now) return 'revokedGrant';
  if (row.until && Date.parse(row.until) <= now) return 'expiredGrant';
  if (row.from && Date.parse(row.from) > now) return 'futureGrant';
  return 'currentGrant';
}
