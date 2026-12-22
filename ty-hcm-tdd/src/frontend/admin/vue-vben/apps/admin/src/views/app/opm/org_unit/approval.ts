// 原组织节点只接受服务端核准件，前端没有构建申请内容的入口。
import type {
  OrgApproval,
  OrgReview,
  OrgTree,
} from '#/api/composables/enterprise-org';

const changes = new Set(['DISABLE', 'MERGE', 'MOVE', 'UPDATE']);

// 新增事项从上级发起，其他变更始终按源节点的稳定编号匹配。
export function approvalsFor(tree: OrgTree, id?: number) {
  if (
    !tree.managed ||
    !tree.guardVersion ||
    !tree.today ||
    tree.day !== tree.today ||
    !id
  )
    return [];
  return (tree.approvals ?? []).filter((item) => {
    if (!item.approvalId || !item.action || !item.effectiveOn) return false;
    if (item.action === 'CREATE') return item.parentId === id;
    return changes.has(item.action) && item.orgId === id;
  });
}

// 企业版本、核准件内容和操作所需路径缺少任一项都不能确认。
export function matchesReview(
  tree: OrgTree,
  selected: OrgApproval | undefined,
  result: OrgReview,
) {
  const approved = result.approval;
  if (
    !selected ||
    !approved ||
    !result.effectiveAt ||
    result.guardVersion !== tree.guardVersion
  )
    return false;
  // 新增没有原路径，停用或被合并后原组织不一定有有效路径。
  if (selected.action !== 'CREATE' && !result.before) return false;
  if (!['DISABLE', 'MERGE'].includes(selected.action ?? '') && !result.after)
    return false;
  // 对照双方所有已返回字段，不以核准号相等视作内容一致。
  const keys = Object.keys({
    ...approved,
    ...selected,
  }) as (keyof OrgApproval)[];
  return keys.every((key) => approved[key] === selected[key]);
}
