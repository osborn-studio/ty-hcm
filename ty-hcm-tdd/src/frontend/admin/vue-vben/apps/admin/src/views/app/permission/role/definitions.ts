// 业务角色与 Holo 目录以稳定编号关联，各自保留其乐观锁版本。
import type { Row } from '../../directory/model';

import type { HcmRole, HcmRoleChange } from '#/api';
import type {
  ImpactValues,
  RoleAction,
  RoleFields,
} from '#/views/hcm/roles/role-form';

import {
  availableActions,
  checkForm,
  cleanFields,
  validImpact,
} from '#/views/hcm/roles/role-form';

import { change } from '../../directory/model';

export type DefinitionAction = 'DELETE' | RoleAction;
export type DefinitionFields = { code: string } & RoleFields;
interface RoleFilter {
  keyword: string; // 名称和稳定编码
  kind: string; // 角色来源
  state: string; // 业务状态
  page: number; // 当前页
  size: number; // 分页大小
}

// 未启用账套和角色服务的目录继续使用原来的权限树和表单。
export function enabledDefinitions(codes: string[]) {
  if (codes.includes('hcm:books:required')) return false;
  return ['directory:role:read', 'hcm:books:enabled', 'hcm:role:read'].every(
    (key) => codes.includes(key),
  );
}

// 仅有目录维护权限的账号仍可使用原树，选账后不可借此新建或改变角色身份。
export function canEditTree(row?: Row) {
  if (!row?.id || !row.version || row.protected) return false;
  const role = row.definition;
  return (
    !role ||
    (role.kind === 'CUSTOM' &&
      ['DISABLED', 'DRAFT', 'ENABLED'].includes(role.state ?? ''))
  );
}

// 目录和业务版本必须分开。即使表单附加其他字段也仅提交权限编号差异。
export function treeChange(row: Row, draft: Row, key: string) {
  if (!canEditTree(row)) return;
  return change(
    'role',
    row,
    { ...row, permissionIds: draft.permissionIds },
    key,
  );
}

// 业务列表可以保留归档记录。缺少同一目录记录时不提供目录写入版本。
function attach(definition: HcmRole, directory?: Row) {
  const { id, code, name, description, state } = definition;
  const matched = code && directory?.code === code ? directory : undefined;
  return {
    ...matched,
    definition,
    id,
    code,
    name,
    description,
    status: state === 'ENABLED' ? 'ON' : 'OFF',
    protected: definition.kind !== 'CUSTOM' || Boolean(matched?.protected),
  };
}

// 对全部可见业务角色先筛选再分页，避免在当前十条内搜索而漏掉其他页。
export function definitionPage(
  list: HcmRole[],
  rows: Row[],
  filter: RoleFilter,
) {
  const { keyword, kind, state, page, size } = filter;
  const term = keyword.trim().toLowerCase();
  const selected = list.filter(
    (row) =>
      (!kind || row.kind === kind) &&
      (!state || row.state === state) &&
      (!term ||
        [row.code, row.name].some((value) =>
          value?.toLowerCase().includes(term),
        )),
  );
  const index = new Map(
    rows.filter((row) => row.id).map((row) => [row.id, row]),
  );
  const items = selected
    .slice((page - 1) * size, page * size)
    .map((row) => attach(row, index.get(row.id)));
  return { items, total: String(selected.length) };
}

// 只有初版草稿展示删除按钮。历史、引用仍由服务端逐次复核。
export function lifecycle(row: HcmRole, writable: boolean): DefinitionAction[] {
  const actions = availableActions(row.kind, row.state, writable);
  if (actions.length > 0 && row.state === 'DRAFT' && row.version === '1')
    return [...actions, 'DELETE'];
  return actions;
}

// 稳定编码只允许在新建企业角色时输入，禁用平台和人事保留前缀。
export function definitionError(
  action: DefinitionAction,
  values: DefinitionFields,
) {
  if (
    action === 'CREATE' &&
    !/^(?!platform:|hcm:)[\u0021-\u007E]{1,128}$/iu.test(values.code.trim())
  )
    return 'code';
  return checkForm(action === 'DELETE' ? 'ARCHIVE' : action, values);
}

// 只提交本次动作所需的字段。编辑时不允许通过表单改写原始编码。
export function definitionChange(
  action: DefinitionAction,
  values: DefinitionFields,
  row?: HcmRole,
): HcmRoleChange {
  const { name, description, reason } = cleanFields(values);
  const editable = action === 'CREATE' || action === 'EDIT';
  return {
    action,
    reason,
    name: editable ? name : undefined,
    description: editable ? description : undefined,
    code: action === 'CREATE' ? values.code.trim() : undefined,
    id: row?.id ?? 0,
    expectedVersion: row?.version ?? '0',
    requestKey: crypto.randomUUID(),
    guardVersion: undefined,
  };
}

// 删除与归档都需确认已没有在用引用，而且不可省略任何一种统计。
export function verifiedImpact(action: DefinitionAction, impact: ImpactValues) {
  return validImpact(action === 'DELETE' ? 'ARCHIVE' : action, impact);
}
