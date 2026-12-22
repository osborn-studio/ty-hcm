// 模板来自已授权的业务目录。切勿把当前权限或通用权限树当成可转授项。
import type {
  RoleTemplate,
  TemplateChange,
  TemplateImpact,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

export type TemplateAction = 'COPY' | 'EDIT' | 'RESTORE';
type Counts = Pick<
  TemplateImpact,
  'books' | 'guardVersion' | 'members' | 'ranges' | 'rules' | 'tasks'
>;

// 能恢复取决于已核准模板版本。复制只允许从已启用角色到新建的空白草稿。
export function canPublish(
  action: TemplateAction,
  target: RoleTemplate,
  writable: boolean,
  source?: RoleTemplate,
) {
  const role = target.role;
  if (
    !writable ||
    !role?.id ||
    !target.revision ||
    !['DRAFT', 'ENABLED'].includes(role.state ?? '')
  )
    return false;
  if (action === 'RESTORE') return Boolean(target.defaultVersion);
  if (action === 'EDIT') return true;
  return Boolean(
    role.state === 'DRAFT' &&
      role.version === '1' &&
      source?.role?.id &&
      source.role.state === 'ENABLED' &&
      source.role.id !== role.id &&
      source.revision &&
      source.copyable?.length,
  );
}

// 拷贝允许字段与对象数组，避免草稿和原始快照共用引用。
function clone(rules: TemplateRule[] = []) {
  return rules.map(({ bookId, itemId, objectIds, sourceVersion, until }) => ({
    bookId,
    itemId,
    sourceVersion,
    until,
    objectIds: [...(objectIds ?? [])],
  }));
}

// 恢复仅能原样提交核准内容，复制只读服务端裁剪后的清单。
export function draftRules(
  action: TemplateAction,
  target: RoleTemplate,
  source?: RoleTemplate,
) {
  if (action === 'COPY') return clone(source?.copyable);
  return clone(action === 'RESTORE' ? target.defaults : target.current);
}

// 目录和动作都匹配才能复用本次规则。
function ruleKey(row: TemplateRule) {
  return JSON.stringify([row.bookId, row.itemId]);
}

// 查找稳定版本下的可转授对象，禁止拿错同名动作。
export function findItem(target: RoleTemplate, rule: TemplateRule) {
  const catalog = target.catalogs?.find(
    (row) =>
      row.bookId === rule.bookId && row.sourceVersion === rule.sourceVersion,
  );
  return catalog?.items?.find((item) => item.id === rule.itemId);
}

// 复制时可缩短期限和缩减对象，不能借复制新增一条授权。
function beyondLimit(rule: TemplateRule, allowed: TemplateRule[]) {
  const limit = allowed.find((row) => ruleKey(row) === ruleKey(rule));
  return (
    !limit ||
    rule.sourceVersion !== limit.sourceVersion ||
    !(Date.parse(rule.until ?? '') <= Date.parse(limit.until ?? '')) ||
    rule.objectIds?.some((id) => !limit.objectIds?.includes(id))
  );
}

// 每个账套的同一事项最多出现一次，空清单允许主动撤销已有上限。
export function invalidRules(
  target: RoleTemplate,
  rules: TemplateRule[],
  allowed?: TemplateRule[],
) {
  const keys = new Set(rules.map((rule) => ruleKey(rule)));
  if (keys.size !== rules.length) return true;
  return rules.some((rule) => {
    const item = findItem(target, rule);
    const ids = rule.objectIds ?? [];
    if (!item || ids.length === 0 || new Set(ids).size !== ids.length)
      return true;
    if (!(Date.parse(rule.until ?? '') > Date.now())) return true;
    if (ids.some((id) => !item.objects?.some((object) => object.id === id)))
      return true;
    return Boolean(allowed && beyondLimit(rule, allowed));
  });
}

// 预览时固定目标、来源与目录修订，确认时只能补充预览返回的授权版本。
export function templateChange(
  action: TemplateAction,
  target: RoleTemplate,
  values: { reason: string; rules: TemplateRule[] },
  source?: RoleTemplate,
): TemplateChange {
  const copying = action === 'COPY';
  return {
    action,
    roleId: target.role?.id,
    expectedVersion: target.role?.version,
    revision: target.revision,
    sourceId: copying ? source?.role?.id : undefined,
    sourceRevision: copying ? source?.revision : undefined,
    rules: clone(action === 'RESTORE' ? target.defaults : values.rules),
    reason: values.reason.trim(),
    requestKey: crypto.randomUUID(),
    guardVersion: undefined,
  };
}

// 同一对象集合排序不同不产生授权变化。
function comparable(row: TemplateRule) {
  return JSON.stringify([
    row.sourceVersion,
    Date.parse(row.until ?? ''),
    [...(row.objectIds ?? [])].sort(),
  ]);
}

// 使用服务器预览的结果标注新增、删除和调整，回显原值以便逐项核对。
export function ruleChanges(
  before: TemplateRule[] = [],
  after: TemplateRule[] = [],
) {
  const next = new Map(after.map((row) => [ruleKey(row), row]));
  const result: {
    action: string;
    after?: TemplateRule;
    before?: TemplateRule;
  }[] = [];
  for (const row of before) {
    const other = next.get(ruleKey(row));
    next.delete(ruleKey(row));
    if (!other) result.push({ action: 'removed', before: row });
    else if (comparable(row) !== comparable(other))
      result.push({ action: 'changed', before: row, after: other });
  }
  for (const row of next.values()) result.push({ action: 'added', after: row });
  return result;
}

// 缺少任一项影响或授权版本均不可确认。数量和版本保持十进制字符串。
export function templateReady(impact: Counts) {
  const values = [
    impact.members,
    impact.books,
    impact.ranges,
    impact.rules,
    impact.tasks,
    impact.guardVersion,
  ];
  return values.every((value) => /^\d+$/u.test(value ?? ''));
}
