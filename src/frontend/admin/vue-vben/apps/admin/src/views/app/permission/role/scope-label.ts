// 成员预览以角色、动作、目录版本和对象稳定键核对同源资料。
import type {
  HcmAllocationInput,
  HcmAllocationView,
  HcmPersonalScopes,
  HcmScopeItem,
  HcmScopeObject,
} from '#/api';

import { compareInstant, contextIssue, wallTime } from './scope-time';

type Review = NonNullable<import('#/api').HcmAllocationImpact['review']>;
type ReviewLine = NonNullable<Review['afterRows']>[number];
type Context = NonNullable<HcmPersonalScopes['context']>;

/** 普通名称缺失时显示待核对状态，不使用内部编码凑名称。 */
export function scopeName(name: string | undefined, pending = '—'): string {
  return name || pending;
}

/** 严格业务日期校验，含首末日且不能倒置。 */
function validDates(row: ReviewLine): boolean {
  const { dateFrom, dateTo } = row;
  if (!dateFrom || !dateTo || dateTo < dateFrom) return false;
  return [dateFrom, dateTo].every((day) => {
    const date = new Date(`${day}T00:00:00Z`);
    return (
      /^\d{4}-\d{2}-\d{2}$/u.test(day) &&
      Number.isFinite(date.valueOf()) &&
      date.toISOString().slice(0, 10) === day
    );
  });
}

// 普通页面折叠空白，不能凭不可见的空白差异让经办人辨认对象。
function visible(value?: string) {
  return value?.trim().replaceAll(/\s+/gu, ' ') ?? '';
}

// 两类目录只共用名称核对规则，各自传入本次获权的对象集合。
type NamedObject = Pick<HcmScopeObject, 'group' | 'id' | 'name'>;

// 只在同一获权集合内按普通名称分组，内部编号仅用于定位行。
function visibleGroups(objects: NamedObject[]) {
  const names = new Map<string, Map<string, string>>();
  for (const row of objects) {
    if (!row.id) continue;
    const name = visible(row.name);
    const groups = names.get(name) ?? new Map<string, string>();
    groups.set(row.id, visible(row.group));
    names.set(name, groups);
  }
  return names;
}

// 重名时双方都要有可区分的获权工资组。缺组时不猜测归属。
export function ambiguousObjectIds(objects: NamedObject[]) {
  const ambiguous = new Set<string>();
  for (const groups of visibleGroups(objects).values()) {
    if (groups.size < 2) continue;
    const counts = new Map<string, number>();
    for (const group of groups.values())
      counts.set(group, (counts.get(group) ?? 0) + 1);
    for (const [id, group] of groups)
      if (counts.has('') || counts.get(group) !== 1) ambiguous.add(id);
  }
  return ambiguous;
}

// 角色成员仍只核对本事项的可选和已选集合，不借用直授候选。
export function ambiguousScopeIds(item: HcmScopeItem) {
  const ids = new Set([...(item.limit ?? []), ...(item.selected ?? [])]);
  return ambiguousObjectIds(
    (item.objects ?? []).filter((row) => row.id && ids.has(row.id)),
  );
}

/** 同一来源版本内只允许唯一事项与唯一对象映射。 */
function sourceLine(row: ReviewLine, view: HcmAllocationView) {
  const items = (view.items ?? []).filter((item) => item.id === row.itemId);
  const item = items.length === 1 ? items[0] : undefined;
  const objects = (item?.objects ?? []).filter(
    (object) => object.id === row.objectId,
  );
  return items.length === 1 && objects.length === 1
    ? { item, object: objects[0] }
    : undefined;
}

/** 缺名时可使用同版目录唯一映射，仍缺资料则停止确认。 */
function resolveLine(
  row: ReviewLine,
  view: HcmAllocationView,
): ReviewLine | undefined {
  if (!row.itemId || !row.objectId || !row.until || !validDates(row)) return;
  const zone = view.context?.timeZone ?? '';
  // 即时与固定起点互斥，截止必须严格晚于固定起点。
  if (
    !wallTime(row.until, zone) ||
    (row.immediate
      ? Boolean(row.from)
      : !(compareInstant(row.until, row.from) > 0))
  )
    return;
  const source = sourceLine(row, view);
  if (!source?.item || !source.object) return;
  // 稳定键匹配不代表经办人能在本次可见范围内区分对象。
  if (ambiguousScopeIds(source.item).has(row.objectId)) return;
  if (source.item.name && row.itemName && row.itemName !== source.item.name)
    return;
  if (
    source.object.name &&
    row.objectName &&
    row.objectName !== source.object.name
  )
    return;
  if (source.object.group && row.group && source.object.group !== row.group)
    return;
  const itemName = row.itemName || source.item.name;
  const objectName = row.objectName || source.object.name;
  if (!itemName || !objectName || Number.isNaN(Date.parse(row.until))) return;
  return {
    ...row,
    group: row.group || source.object.group,
    itemName,
    objectName,
  };
}

/** 零侧可以省略数组，正计数必须与结构化行一一对应。 */
function resolveSide(
  count: number | undefined,
  rows: ReviewLine[] | undefined,
  view: HcmAllocationView,
): ReviewLine[] | undefined {
  if (rows !== undefined && !Array.isArray(rows)) return;
  const keys = (rows ?? []).map((row) =>
    JSON.stringify([row?.itemId, row?.objectId]),
  );
  if (new Set(keys).size !== keys.length) return;
  const size = count ?? 0;
  if (!Number.isInteger(size) || size < 0 || (!rows && size > 0)) return;
  if ((rows?.length ?? 0) !== size) return;
  const resolved = (rows ?? []).map((row) => resolveLine(row, view));
  return resolved.every((row) => row !== undefined) ? resolved : undefined;
}

/** 预览上下文必须属于原读取的同一账套、角色、动作和版本。 */
function matchesSource(
  input: HcmAllocationInput,
  review: Review,
  view: HcmAllocationView,
): boolean {
  return (
    !!input.roleId &&
    !!input.sourceVersion &&
    ['ASSIGN', 'REVOKE'].includes(input.action ?? '') &&
    input.roleId === view.roleId &&
    review.roleId === view.roleId &&
    input.action === review.action &&
    input.sourceVersion === view.sourceVersion &&
    review.sourceVersion === view.sourceVersion &&
    (input.userId ?? 0) === (view.userId ?? 0) &&
    !contextIssue(
      view.context as Context | undefined,
      review.context as Context | undefined,
    )
  );
}

/** 返回可直接展示的两侧结构化行，任一必要依据矛盾则整体不可用。 */
export function resolveMemberReview(
  input: HcmAllocationInput,
  review: Review,
  view: HcmAllocationView,
) {
  if (!matchesSource(input, review, view)) return;
  const before = resolveSide(review.beforeCount, review.beforeRows, view);
  const after = resolveSide(review.afterCount, review.afterRows, view);
  if (!before || !after || (input.action === 'REVOKE' && after.length > 0))
    return;
  return { before, after };
}

// 用同一核准目录与服务端行逐项重建旧协议显示值，仅用于比对，不放入普通页面。
function originalLine(row: ReviewLine, view: HcmAllocationView) {
  const object = sourceLine(row, view)?.object;
  if (!object?.kind || !object.key) return;
  const label = `${row.itemName} · ${row.objectName} [${object.kind}/${
    object.key
  }]`;
  const group = row.group ? ` · ${row.group}` : '';
  const start = row.immediate ? '确认时生效' : row.from;
  return `${label + group} · 分配 ${start} 至 ${row.until}（不含） · 业务日 ${
    row.dateFrom
  } 至 ${row.dateTo}（含）`;
}

// 只有返回了旧原文时才参与交叉核对。保留响应，任何差异阻止确认。
function originalMatches(
  raw: string[] | undefined,
  rows: ReviewLine[],
  view: HcmAllocationView,
) {
  if (raw === undefined) return true;
  return (
    Array.isArray(raw) &&
    raw.length === rows.length &&
    rows.every((row, n) => raw[n] === originalLine(row, view))
  );
}

// 核对选择集合使用组合键，绝不以名字或行序替代授权对象。
function sameChoices(input: HcmAllocationInput, rows: ReviewLine[]) {
  const keys = (input.choices ?? []).flatMap((choice) =>
    (choice.objectIds ?? []).map((id) => JSON.stringify([choice.itemId, id])),
  );
  const returned = new Set(
    rows.map((row) => JSON.stringify([row.itemId, row.objectId])),
  );
  return (
    keys.length === returned.size &&
    new Set(keys).size === keys.length &&
    keys.every((key) => returned.has(key))
  );
}

// 每笔申请须有唯一的服务端响应和本版目录。原申请截止与逐行收紧后的截止分开核对。
export function verifiedImpact(
  input: HcmAllocationInput,
  scope: import('#/api').HcmAllocationImpact,
  view: HcmAllocationView,
) {
  if (!scope.review) return false;
  const resolved = resolveMemberReview(input, scope.review, view);
  if (
    !resolved ||
    !originalMatches(scope.before, resolved.before, view) ||
    !originalMatches(scope.after, resolved.after, view)
  )
    return false;
  if (input.action === 'REVOKE') return true;
  return (
    compareInstant(scope.until, input.until) === 0 &&
    sameChoices(input, resolved.after) &&
    // 原申请可被收紧截止，不能将预约起点悄悄改为即时或其他时刻。
    resolved.after.every(
      (row) =>
        compareInstant(row.until, scope.until) <= 0 &&
        (input.from
          ? compareInstant(row.from, input.from) === 0
          : row.immediate === true),
    )
  );
}
