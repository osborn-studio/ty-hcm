// 模板规则写给人看的换算。只决定怎么写，不参与任何权限判断。
import type { ruleChanges } from './template';

import type {
  RoleTemplate,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

import { findItem } from './template';

/** 一条规则的改前改后。 */
export type RuleChange = ReturnType<typeof ruleChanges>[number];

/** 会收回的一项：事项名称和少掉的范围。 */
export interface TakenItem {
  name: string;
  objects: string[];
}

/** 事项名称。目录里找不到时写传入的说明，不显示内部编号。 */
export function ruleName(
  target: RoleTemplate,
  rule: TemplateRule | undefined,
  missing: string,
) {
  return (rule && findItem(target, rule)?.name) || missing;
}

/** 范围名称，一处一个。认不出的也占一位，不会悄悄少一项。 */
export function ruleObjects(
  target: RoleTemplate,
  rule: TemplateRule | undefined,
  missing: string,
) {
  const rows = rule && findItem(target, rule)?.objects;
  return (rule?.objectIds ?? []).map(
    (id) => rows?.find((row) => row.id === id)?.name || missing,
  );
}

/** 这次会收回什么。整项撤掉的列全部范围，缩小的只列少掉的范围。 */
export function takenBack(
  target: RoleTemplate,
  changes: readonly RuleChange[],
  missing: string,
): TakenItem[] {
  return changes.flatMap(({ after, before }) => {
    // 新增的规则没有可以收回的内容。
    if (!before) return [];
    const kept = new Set(after?.objectIds);
    const objectIds = before.objectIds?.filter((id) => !kept.has(id)) ?? [];
    if (after && objectIds.length === 0) return [];
    const objects = ruleObjects(target, { ...before, objectIds }, missing);
    return [{ name: ruleName(target, before, missing), objects }];
  });
}
