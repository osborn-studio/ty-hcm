// 把页面选择转换为带服务端原版本的最小请求。
import type {
  HcmAccount,
  HcmAllocationImpact,
  HcmAllocationInput,
  HcmAllocationView,
  HcmRole,
  HcmScopeChoice,
  HcmScopeItem,
} from '#/api';

export type Operation = 'ASSIGN' | 'LIMIT' | 'REVOKE';
export interface GroupChoice {
  /** 独立事项编号。 */
  id: string;
  /** 原始对象编号。 */
  ids: string[];
  /** 可选的历史业务日期。 */
  dateFrom: string;
  /** 包含的最后业务日。 */
  dateTo: string;
}
export type Draft = ReturnType<typeof editScope>;
interface Result {
  /** 校验失败时的提示。 */
  error?: string;
  /** 完整意图。 */
  input?: HcmAllocationInput;
}
/** 交接预设受独立流程保护。 */
export function eligible(r: Partial<HcmRole>) {
  return (
    !!r.id && !!r.code && r.code !== 'platform:admin' && r.state === 'ENABLED'
  );
}
/** 只有已关联的正常账号能进入办理。 */
export function selectable(r?: Partial<HcmAccount>) {
  return !!r?.id && r.status === 'NORMAL' && !!r.personKey;
}
/** 服务端时刻转换为本机输入值，保留秒。 */
export function localTime(value?: string) {
  if (!value) return '';
  const time = new Date(value);
  if (!Number.isFinite(time.valueOf())) return '';
  return new Date(time.valueOf() - time.getTimezoneOffset() * 60_000)
    .toISOString()
    .slice(0, 19);
}
/** 草稿独立于只读配置，立即生效与未来预约分别处理。 */
export function editScope(view: HcmAllocationView, index = 0) {
  const items = view.items ?? [];
  const limit = !view.userId;
  const until = limit ? items[index]?.until : view.until;
  const groups = items.map((item) => ({
    id: item.id ?? '',
    ids: [...(limit ? (item.limit ?? []) : (item.selected ?? []))],
    dateFrom: item.dateFrom ?? '',
    dateTo: item.dateTo ?? '',
  }));
  return {
    groups,
    index,
    reason: '',
    from:
      view.from && Date.parse(view.from) > Date.now()
        ? localTime(view.from)
        : '',
    until: localTime(until),
  };
}
/** 核准对象和授权上限共同决定成员可选项。 */
export function objects(item: HcmScopeItem, limit: boolean) {
  return (item.objects ?? []).filter(
    (o) => o.id && (limit || (item.usable && item.limit?.includes(o.id))),
  );
}
/** 业务日必须同时提供，禁止浏览器自动归一化非法日期。 */
function validDay(day: string) {
  return (
    /^\d{4}-\d{2}-\d{2}$/.test(day) &&
    Number.isFinite(Date.parse(day)) &&
    new Date(day).toISOString().slice(0, 10) === day
  );
}
/** 单一事项不能从其他组或其他动作借用授权。 */
function invalidGroup(
  item: HcmScopeItem,
  group: GroupChoice,
  d: Draft,
  limit: boolean,
) {
  if (item.id !== group.id || new Set(group.ids).size !== group.ids.length)
    return 'outside';
  const available = new Set(objects(item, limit).map((o) => o.id));
  if (group.ids.some((id) => !available.has(id))) return 'outside';
  if (limit) return;
  if (!item.until || !(Date.parse(item.until) >= Date.parse(d.until)))
    return 'outside';
  const { dateFrom: a, dateTo: b } = group;
  if ((a || b) && (!validDay(a) || !validDay(b) || b < a)) return 'datesError';
}
/** 生成独立选择项。空分配不复制其他角色或事项。 */
function selections(v: HcmAllocationView, d: Draft, limit: boolean) {
  const choices: HcmScopeChoice[] = [];
  for (const [n, g] of d.groups.entries()) {
    if (limit ? n !== d.index : g.ids.length === 0) continue;
    const item = v.items?.[n];
    if (!item) return { error: 'outside' };
    const error = invalidGroup(item, g, d, limit);
    if (error) return { error };
    choices.push({
      itemId: g.id,
      objectIds: [...g.ids],
      dateFrom: limit ? undefined : g.dateFrom || undefined,
      dateTo: limit ? undefined : g.dateTo || undefined,
    });
  }
  if (limit && choices.length !== 1) return { error: 'outside' };
  return { choices };
}
/** 校验申请时段，不能将过期表单原样提交。 */
function checkTimes(d: Draft) {
  const now = Date.now();
  const start = d.from ? Date.parse(d.from) : now;
  return start >= now && Date.parse(d.until) > start;
}
// 角色上限不指定成员，撤销必须对应原有分配。
function validTarget(v: HcmAllocationView, action: Operation) {
  if (!v.roleId || !v.guardVersion || !v.sourceVersion) return false;
  if (action === 'REVOKE' && !v.assigned) return false;
  return action === 'LIMIT' ? !v.userId : !!v.userId;
}
/** 时间和业务对象只在分配及上限调整时提交。 */
function scopeFields(v: HcmAllocationView, d: Draft, action: Operation) {
  // 生成契约为撤销保留空字段，序列化时不发送。
  if (action === 'REVOKE') {
    return {
      fields: { choices: undefined, from: undefined, until: undefined },
    };
  }
  if (!checkTimes(d)) return { error: 'timeError' };
  const selected = selections(v, d, action === 'LIMIT');
  if (selected.error) return { error: selected.error };
  return {
    fields: {
      choices: selected.choices,
      from: d.from ? new Date(d.from).toISOString() : undefined,
      until: new Date(d.until).toISOString(),
    },
  };
}
/** 仅确认前的预览包含原因与数据明细。 */
export function makeRequest(
  v: HcmAllocationView,
  d: Draft,
  action: Operation,
): Result {
  const reason = d.reason.trim();
  if (!reason || [...reason].length > 500) return { error: 'reasonError' };
  if (!validTarget(v, action)) return { error: 'invalid' };
  const { error, fields } = scopeFields(v, d, action);
  if (!fields) return { error };
  // 预览时为整份意图建立一次请求标识。
  return {
    input: {
      action,
      reason,
      ...fields,
      requestKey: crypto.randomUUID(),
      roleId: v.roleId,
      userId: v.userId ?? 0,
      sourceVersion: v.sourceVersion,
      guardVersion: v.guardVersion,
    },
  };
}
/** 受理只携带原有回查标识，重试不能产生新请求号。 */
export function reviewScope(
  input: HcmAllocationInput,
  impact: Partial<HcmAllocationImpact>,
) {
  const { action, userId, roleId, requestKey } = input;
  const { ticket, guardVersion } = impact;
  if (
    !ticket ||
    !requestKey ||
    !roleId ||
    !guardVersion ||
    guardVersion !== input.guardVersion
  )
    return;
  return {
    command: Object.freeze({ action, roleId, userId, requestKey, ticket }),
    expires: Date.now() + 600_000,
  };
}
