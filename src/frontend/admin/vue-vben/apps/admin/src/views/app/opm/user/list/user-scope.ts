// 一个业务角色对应一份独立账套范围，禁止从账号原身份推导新身份权限。
import type { Row } from '../../../directory/model';

import type { HcmAccount, HcmAllocationView } from '#/api';

import { editScope, objects } from '#/views/hcm/allocations/scope-form';

export type AllocationDraft = ReturnType<typeof scopeDraft>;

// 受保护的业务预设也可按范围分配，管理员必须走独立的增设与交接入口。
export function availableRoles(rows: Row[], selected: number[]) {
  return rows.flatMap(({ id, name, code, status }) =>
    id &&
    code &&
    status === 'ON' &&
    code !== 'platform:admin' &&
    !selected.includes(id)
      ? [{ value: id, label: [name, code].filter(Boolean).join(' · ') }]
      : [],
  );
}

// 未建账号或身份即将改变时读取角色上限，不加载上一身份的授权。
export function scopeTarget(
  account: Partial<HcmAccount> | undefined,
  identity: string,
) {
  return identity || !account?.personKey ? 0 : (account.id ?? 0);
}

// 新身份不能把角色上限当作本人授权。仅原账号调整时回显该成员已选对象。
export function scopeDraft(
  view: HcmAllocationView,
  action: 'ASSIGN' | 'REVOKE',
) {
  const draft = editScope(view);
  if (!view.userId) {
    draft.until = '';
    draft.from = '';
    for (const group of draft.groups) {
      group.ids = [];
      group.dateFrom = '';
      group.dateTo = '';
    }
  }
  return { ...draft, action, view };
}

// 无效的日历日期不允许被浏览器自动归一化。
function validDay(value: string) {
  return (
    /^\d{4}-\d{2}-\d{2}$/u.test(value) &&
    Number.isFinite(Date.parse(value)) &&
    new Date(value).toISOString().slice(0, 10) === value
  );
}

// 仅从同一业务事项的可用上限取对象，业务日期和授权窗口分别核验。
function checkGroup(draft: AllocationDraft, index: number) {
  const group = draft.groups[index];
  if (!group?.ids.length) return;
  const item = draft.view.items?.[index];
  if (
    !item ||
    item.id !== group.id ||
    !item.until ||
    Date.parse(item.until) < Date.parse(draft.until)
  )
    return 'outside';
  const allowed = new Set(objects(item, false).map((row) => row.id));
  if (group.ids.some((id) => !allowed.has(id))) return 'outside';
  const { dateFrom, dateTo } = group;
  if (
    (dateFrom || dateTo) &&
    (!validDay(dateFrom) || !validDay(dateTo) || dateTo < dateFrom)
  )
    return 'datesError';
}

// 版本变化后必须整体重读，撤销不能替代一次未授权的分配。
export function scopeProblem(draft: AllocationDraft, guardVersion?: string) {
  const view = draft.view;
  if (
    !guardVersion ||
    guardVersion !== view.guardVersion ||
    !view.sourceVersion ||
    !view.roleId
  )
    return 'stale';
  if (draft.action === 'REVOKE')
    return view.assigned ? undefined : 'rolesError';
  const now = Date.now();
  const start = draft.from ? Date.parse(draft.from) : now;
  if (!(start >= now && Date.parse(draft.until) > start)) return 'timeError';
  for (const index of draft.groups.keys()) {
    const issue = checkGroup(draft, index);
    if (issue) return issue;
  }
}

// 提交只保留已选对象及其业务日。撤销不夹带新期限或事项。
export function scopeFields(draft: AllocationDraft) {
  const { view, action } = draft;
  const apply = action === 'ASSIGN';
  return {
    action,
    roleId: view.roleId,
    sourceVersion: view.sourceVersion,
    from: apply && draft.from ? new Date(draft.from).toISOString() : undefined,
    until:
      apply && draft.until ? new Date(draft.until).toISOString() : undefined,
    choices: apply
      ? draft.groups
          .filter((group) => group.ids.length > 0)
          .map((group) => ({
            itemId: group.id,
            objectIds: [...group.ids],
            dateFrom: group.dateFrom || undefined,
            dateTo: group.dateTo || undefined,
          }))
      : undefined,
  };
}
