// 一个业务角色对应一份独立账套范围，禁止从账号原身份推导新身份权限。
import type { Row } from '../../../directory/model';

import type { HcmAccount, HcmAllocationView } from '#/api';

import { editScope, objects } from '#/views/hcm/allocations/scope-form';

import { ambiguousScopeIds } from '../../../permission/role/scope-label';
import {
  compareInstant,
  contextIssue,
  wallTime,
  zonedInstant,
} from '../../../permission/role/scope-time';

export type AllocationDraft = ReturnType<typeof scopeDraft>;

/** 当前草稿只使用已获权的账套时区。 */
function draftZone(draft: AllocationDraft): string {
  return draft.view.context?.timeZone ?? '';
}

/** 浏览器会省掉为零的秒，补齐后才能比较和换算。 */
function fullWall(value: string) {
  return value.length === 16 ? `${value}:00` : value;
}

/** 墙钟输入与同版原始上限相互转换。 */
function draftInstant(
  value: string,
  draft: AllocationDraft,
  preserve?: string,
) {
  return zonedInstant(fullWall(value), draftZone(draft), preserve);
}

// 只按已选事项和对象的组合核对，保留最早上限的纳秒原值。
export function selectedLimit(draft: AllocationDraft) {
  let limit: string | undefined;
  for (const group of draft.groups) {
    if (group.ids.length === 0) continue;
    const items = draft.view.items?.filter((item) => item.id === group.id);
    const item = items?.length === 1 ? items[0] : undefined;
    if (
      !item?.usable ||
      !item.until ||
      !Number.isFinite(compareInstant(item.until, item.until))
    )
      return;
    const allowed = objects(item, false);
    if (
      group.ids.some(
        (id) => allowed.filter((obj) => obj.id === id).length !== 1,
      )
    )
      return;
    if (!limit || compareInstant(item.until, limit) < 0) limit = item.until;
  }
  return limit;
}

// 既有截止不随重新勾选而延长；显式使用上限时取该上限。
function originalUntil(draft: AllocationDraft) {
  const limit = selectedLimit(draft);
  const original = draft.view.userId ? draft.view.until : undefined;
  const wall = fullWall(draft.until);
  if (limit && wallTime(limit, draftZone(draft)) === wall) {
    if (
      !draft.useLimit &&
      original &&
      wallTime(original, draftZone(draft)) === wall &&
      compareInstant(original, limit) < 0
    )
      return original;
    return limit;
  }
  return original;
}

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
  const zone = view.context?.timeZone ?? '';
  const evaluated = view.context?.evaluatedAt || new Date().toISOString();
  // 禁止复用共享表单的浏览器时区值。
  draft.from =
    compareInstant(view.from, evaluated) > 0 ? wallTime(view.from, zone) : '';
  draft.until = wallTime(view.until, zone);
  if (!view.userId) {
    draft.until = '';
    draft.from = '';
    for (const group of draft.groups) {
      group.ids = [];
      group.dateFrom = '';
      group.dateTo = '';
    }
  }
  // opened 是表单刚打开时的内容。空着表示这份草稿本身就是一次更改。
  return { ...draft, action, view, useLimit: false, opened: '' };
}

// 草稿里本人能改的内容。勾选先后和省掉的秒不影响结果，不算不同。
function draftContent(draft: AllocationDraft) {
  const { action, from, groups, reason, until, useLimit } = draft;
  return JSON.stringify({
    action,
    from: fullWall(from),
    groups: groups.map((group) => ({ ...group, ids: [...group.ids].sort() })),
    reason,
    until: fullWall(until),
    useLimit,
  });
}

/** 记下刚打开时的内容。只用于入口带出的表单，不用于撤回和新选的角色。 */
export function markOpened(draft: AllocationDraft) {
  draft.opened = draftContent(draft);
}

/** 和刚打开时相比有没有改过。没有记过的草稿一律算改过。 */
export function draftEdited(draft: AllocationDraft) {
  return draft.opened !== draftContent(draft);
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
  if (!item) return 'outside';
  const requestedUntil = draftInstant(draft.until, draft, originalUntil(draft));
  if (
    item.id !== group.id ||
    !item.until ||
    !requestedUntil ||
    !(compareInstant(item.until, requestedUntil) >= 0)
  )
    return 'outside';
  const allowed = new Set(objects(item, false).map((row) => row.id));
  // 除控件禁用外，再拦截回填或旧草稿中的歧义选择。
  const ambiguous = ambiguousScopeIds(item);
  if (group.ids.some((id) => !allowed.has(id) || ambiguous.has(id)))
    return 'outside';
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
  if (contextIssue(view.context)) return 'timeZone';
  const now = view.context?.evaluatedAt || new Date().toISOString();
  const from = draft.from
    ? draftInstant(draft.from, draft, view.from)
    : undefined;
  const until = draftInstant(draft.until, draft, originalUntil(draft));
  const start = draft.from ? from : now;
  if (!(compareInstant(start, now) >= 0 && compareInstant(until, start) > 0))
    return 'timeError';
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
    from:
      apply && draft.from
        ? draftInstant(draft.from, draft, view.from)
        : undefined,
    until:
      apply && draft.until
        ? draftInstant(draft.until, draft, originalUntil(draft))
        : undefined,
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
