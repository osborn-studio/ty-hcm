// 个人直授绑定独立账号与当前账套，不借用任何角色、其他事项或范围。
import type {
  AccessPanel,
  DirectChange,
  DirectRecord,
} from '#/api/composables/enterprise-access';

import { localTime } from '#/views/hcm/allocations/scope-form';

import { zoneLabel } from '../presentation';

// 当地时间控件始终标明使用的时区，业务日期按账套日历原样发送。
export const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

// 仅接受日期控件的本地日历输入，拒绝隐式归一化或不存在的时间。
export function instant(value: string) {
  if (!/^\d{4}-\d{2}-\d{2}T\d\d:\d\d(?::\d\d)?$/u.test(value)) return;
  const date = new Date(value);
  if (localTime(value) !== (value.length === 16 ? `${value}:00` : value))
    return;
  return date.toISOString();
}

// 带时区的本地时间显示，避免把 UTC 文本直接当作账套当地时间。
export function timeLabel(value?: string, locale = 'zh-CN') {
  return value && localTime(value)
    ? `${localTime(value).replace('T', ' ')} ${zoneLabel(localZone, locale, value)}`
    : '—';
}

// 只允许本次核查的账号和同账套核准目录。
export function validPanel(panel: AccessPanel, userId?: number) {
  return Boolean(
    userId &&
      panel.userId === userId &&
      panel.bookId &&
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

// 校验核准事项与对象的交集、授权时刻和业务日范围。
function selected(panel: AccessPanel, draft: Draft) {
  const { itemId, objectId, dateFrom, dateTo } = draft;
  const item = panel.catalog?.items?.find((row) => row.id === itemId);
  if (
    !itemId ||
    !objectId ||
    !item?.objects?.some((row) => row.id === objectId)
  )
    return;
  if (!['DENY', 'GRANT'].includes(draft.action)) return;
  if (!validDay(dateFrom) || !validDay(dateTo) || dateFrom > dateTo) return;
  // 即时生效由服务端定时；自选时刻必须早于失效时刻。
  const from = instant(draft.from);
  const until = instant(draft.until);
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
  const reason = draft.reason.trim();
  const { userId, revision, guardVersion } = panel;
  if (!validPanel(panel, userId) || !reason) return;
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
    const from = instant(draft.revokeAt);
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
