// 组织申请只组装选中字段，应用和审批走不同的服务端校验。
import type { Row } from '../../directory/model';

import type { OrgIntent, OrgTree } from '#/api/composables/enterprise-org';
import type { WorkDesk, WorkForm } from '#/api/composables/enterprise-workflow';

export type IntentKind =
  | 'CREATE'
  | 'DISABLE'
  | 'LEADER'
  | 'MERGE'
  | 'MOVE'
  | 'RENAME';
export function blankIntent(kind: IntentKind, row: Row, tree: OrgTree) {
  return {
    kind,
    name: kind === 'RENAME' ? (row.name ?? '') : '',
    code: '',
    category: 'DEPARTMENT',
    brand: '',
    leader: undefined as number | undefined,
    clear: false,
    target: undefined as number | undefined,
    date: tree.today ?? '',
    reason: '',
    file: undefined as string | undefined,
  };
}
export type Fields = ReturnType<typeof blankIntent>;
export function actionOf(kind: IntentKind) {
  return kind === 'RENAME' || kind === 'LEADER' ? 'UPDATE' : kind;
}
export function destinationRows(rows: Row[], row: Row, kind: IntentKind) {
  const blocked = new Set([row.id]);
  const children = new Map<number | undefined, (number | undefined)[]>();
  for (const n of rows) {
    const items = children.get(n.parentId) ?? [];
    items.push(n.id);
    children.set(n.parentId, items);
  }
  for (const id of blocked)
    for (const child of children.get(id) ?? []) blocked.add(child);
  return rows.filter(
    (n) =>
      n.status === 'ON' &&
      !blocked.has(n.id) &&
      (kind === 'MERGE'
        ? n.history?.kind === row.history?.kind &&
          n.history?.brand === row.history?.brand
        : n.id !== row.parentId && n.history?.kind !== 'STALL'),
  );
}
// 生成器中数值零和显式清空的含义不同。未选中不发送负责人。
export function makeIntent(
  row: Row,
  tree: OrgTree,
  f: Fields,
  requestKey: string,
): OrgIntent {
  const add = f.kind === 'CREATE';
  const leader = f.kind === 'LEADER';
  const move = f.kind === 'MOVE';
  const rename = f.kind === 'RENAME';
  const parent = tree.items?.find((n) => n.node?.id === f.target);
  const fields: string[] = [];
  if (add) fields.push('name', 'code');
  if (rename) fields.push('name');
  if (leader) fields.push('leaderId');
  const newParent = move ? f.target : undefined;
  const newLead = leader || add ? f.leader : undefined;
  const childBrand =
    f.category === 'BRAND' ? f.brand.trim() : row.history?.brand;
  const moveBrand = move ? parent?.brand : undefined;
  if (add && f.leader) fields.push('leaderId');
  return {
    requestKey,
    guardVersion: tree.guardVersion,
    fields,
    clearLeader: leader && f.clear,
    change: {
      action: actionOf(f.kind),
      approvalId: undefined,
      orgId: add ? undefined : row.id,
      parentId: add ? row.id : newParent,
      mergeId: f.kind === 'MERGE' ? f.target : undefined,
      leaderId: leader && f.clear ? 0 : newLead,
      kind: add ? f.category : undefined,
      brand: add ? childBrand : moveBrand,
      name: add || rename ? f.name.trim() : undefined,
      code: add ? f.code.trim() : undefined,
      reason: f.reason.trim(),
      effectiveOn: f.date,
    },
  };
}
// 申请范围由工作台本次明确授予，不能从名称或管理员身份猜测。
export function workScope(desk: undefined | WorkDesk, row: Row, f: Fields) {
  const matches = desk?.forms?.filter(
    (c) => c.orgId === row.id && c.business === actionOf(f.kind),
  );
  if (matches?.length !== 1) return;
  if (
    (f.kind === 'MOVE' || f.kind === 'MERGE') &&
    !desk?.parents?.some((c) => c.orgId === f.target)
  )
    return;
  return matches[0]?.id;
}
export function asForm(q: OrgIntent, id: string, file?: string): WorkForm {
  const create = q.change?.action === 'CREATE';
  return {
    business: q.change?.action,
    objectId: id,
    organization: q.change,
    evidenceId: file,
    fields: create ? undefined : q.fields,
    guardVersion: create ? undefined : q.guardVersion,
    clearLeader: create ? undefined : q.clearLeader,
  };
}
