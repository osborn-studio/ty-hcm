// 个人直授绑定独立账号与当前账套，不借用任何角色、其他事项或范围。
import type {
  AccessPanel,
  DirectChange,
  DirectRecord,
  TemplateItem,
} from '#/api/composables/enterprise-access';

import { ambiguousObjectIds } from '../permission/role/scope-label';
import {
  formatScopeTime,
  validTimeZone,
  zonedInstant,
} from '../permission/role/scope-time';
import { trimReason } from './reason';

// 当地时间控件始终标明使用的时区，业务日期按账套日历原样发送。
export const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

// 仅接受日期控件的本地日历输入，拒绝隐式归一化或不存在的时间。
export function instant(value: string, zone = localZone) {
  if (!/^\d{4}-\d{2}-\d{2}T\d\d:\d\d(?::\d\d)?$/u.test(value)) return;
  const wall = value.length === 16 ? `${value}:00` : value;
  return zonedInstant(wall, zone);
}

// 带时区的本地时间显示，避免把 UTC 文本直接当作账套当地时间。
export function timeLabel(value?: string, locale = 'zh-CN', zone = localZone) {
  if (!value || !validTimeZone(zone)) return '—';
  return (
    formatScopeTime(
      value,
      { bookId: '0', evaluatedAt: undefined, timeZone: zone },
      locale,
    ) || '—'
  );
}

// 只允许本次核查的账号和同账套核准目录。
export function validPanel(panel: AccessPanel, userId?: number) {
  return Boolean(
    userId &&
      panel.userId === userId &&
      panel.bookId &&
      validTimeZone(panel.timeZone) &&
      panel.guardVersion &&
      panel.revision &&
      (!panel.catalog || panel.catalog.bookId === panel.bookId),
  );
}

// 新草稿默认即时生效，不自动授予事项或对象。
export function initialGrant() {
  return {
    action: 'GRANT',
    itemId: '',
    objectId: '',
    from: '',
    until: '',
    dateFrom: '',
    dateTo: '',
    reason: '',
    recordId: '',
    revokeAt: '',
  };
}
export type Draft = ReturnType<typeof initialGrant>;

// 撤销只关联服务端可撤销的当前修订。
export function revocable(record: DirectRecord) {
  return (
    !!record.id &&
    !!record.version &&
    (!record.revokedAt || Date.parse(record.revokedAt) > Date.now()) &&
    ['ACTIVE', 'PENDING'].includes(record.status ?? '')
  );
}

// 业务日期不依赖浏览器本地时区。
function validDay(value: string) {
  const day = new Date(value);
  return (
    /^\d{4}-\d{2}-\d{2}$/u.test(value) &&
    Number.isFinite(day.valueOf()) &&
    day.toISOString().startsWith(value)
  );
}

// 个人直授只读本次事项的核准目录。缺名或同名不可辨时不允许选择。
export function directObjects(item?: TemplateItem) {
  const objects = item?.objects ?? [];
  const ambiguous = ambiguousObjectIds(objects);
  return objects.map((row) => ({
    ...row,
    disabled: !row.id || !row.name?.trim() || ambiguous.has(row.id),
  }));
}

// 选择器、草稿及回包按同一组稳定键核对，不能凭显示名称反向选对象。
export function directTarget(
  panel: AccessPanel,
  input: Pick<DirectChange, 'itemId' | 'objectId'>,
) {
  if (!input.itemId || !input.objectId) return;
  const items = panel.catalog?.items?.filter((row) => row.id === input.itemId);
  const item = items?.length === 1 ? items[0] : undefined;
  if (!item?.name?.trim()) return;
  // 只在同一事项内定位唯一对象，歧义或无法辨认时不生成申请。
  const matches = directObjects(item).filter(
    (row) => row.id === input.objectId,
  );
  const object = matches.length === 1 ? matches[0] : undefined;
  if (object && !object.disabled)
    return {
      itemName: item.name,
      objectName: object.name,
      group: object.group,
    };
}

// 校验核准事项与对象的交集、授权时刻和业务日范围。
function selected(panel: AccessPanel, draft: Draft) {
  const { itemId, objectId, dateFrom, dateTo } = draft;
  if (!directTarget(panel, draft)) return;
  if (!['DENY', 'GRANT'].includes(draft.action)) return;
  if (!validDay(dateFrom) || !validDay(dateTo) || dateFrom > dateTo) return;
  // 即时生效由服务端定时；自选时刻必须早于失效时刻。
  const from = instant(draft.from, panel.timeZone);
  const until = instant(draft.until, panel.timeZone);
  if (
    !until ||
    (draft.from && !from) ||
    Date.parse(until) <= (from ? Date.parse(from) : Date.now())
  )
    return;
  return { itemId, objectId, dateFrom, dateTo, from, until };
}

// 旧对象、账套和角色不得混入本次申请。
export function directChange(
  panel: AccessPanel,
  draft: Draft,
): DirectChange | undefined {
  const reason = trimReason(draft.reason);
  const { userId, revision, guardVersion } = panel;
  if (!validPanel(panel, userId) || !reason || [...reason].length > 500) return;
  const base = {
    userId,
    revision,
    guardVersion,
    reason,
    requestKey: crypto.randomUUID(),
    action: draft.action,
  };
  // 撤销请求不附带原事项、对象、有效期或未保存的表单字段。
  if (draft.action === 'REVOKE') {
    const record = panel.direct?.find((row) => row.id === draft.recordId);
    if (!record || !revocable(record)) return;
    const from = instant(draft.revokeAt, panel.timeZone);
    if (
      draft.revokeAt &&
      (!from ||
        Date.parse(from) <= Date.now() ||
        Date.parse(from) >= Date.parse(record.revokedAt || record.until || ''))
    )
      return;
    return {
      ...base,
      recordId: record.id,
      recordVersion: record.version,
      from,
    } as DirectChange;
  }
  const request = selected(panel, draft);
  if (request)
    return {
      ...base,
      ...request,
      recordId: undefined,
      recordVersion: undefined,
    };
}

// 只对照本次初值，不改变任一字段的校验策略。
export function closeIntent(draft: Draft, busy: boolean) {
  if (busy) return 'busy';
  const start = initialGrant();
  return (Object.keys(start) as (keyof Draft)[]).some(
    (key) => start[key] !== draft[key],
  )
    ? 'confirm'
    : 'close';
}
