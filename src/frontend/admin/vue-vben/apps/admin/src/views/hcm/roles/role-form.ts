// 角色编辑界面约束。服务端在预览和确认时复核操作资格与业务引用。
export type RoleAction = 'ARCHIVE' | 'CREATE' | 'DISABLE' | 'EDIT' | 'ENABLE';

export interface RoleFields {
  /** 职责说明。 */
  description: string;
  /** 名称由系统在当前企业内判重。 */
  name: string;
  /** 变更原因。 */
  reason: string;
}

export interface ImpactValues {
  /** 企业授权版本，保持十进制字符串。 */
  guardVersion: string | undefined;
  /** 受影响人数。 */
  members: string | undefined;
  /** 关联规则总数。 */
  rules: string | undefined;
  /** 关联任务总数。 */
  tasks: string | undefined;
}

/** 自定义角色根据状态展示操作，其他类型保持只读。 */
export function availableActions(
  kind: string | undefined,
  state: string | undefined,
  canManage: boolean,
): RoleAction[] {
  if (!canManage || kind !== 'CUSTOM') return [];
  switch (state) {
    case 'DISABLED': {
      return ['EDIT', 'ENABLE', 'ARCHIVE'];
    }
    case 'DRAFT': {
      return ['EDIT', 'ENABLE'];
    }
    case 'ENABLED': {
      return ['EDIT', 'DISABLE'];
    }
    default: {
      return [];
    }
  }
}

/** 预览、确认使用同一份字段快照。 */
export function cleanFields(fields: Partial<RoleFields>): RoleFields {
  return {
    description: fields.description?.trim() ?? '',
    name: fields.name?.trim() ?? '',
    reason: fields.reason?.trim() ?? '',
  };
}

/** 按 Unicode 字符计数，返回第一个需要用户修正的字段。 */
export function checkForm(action: RoleAction, values: Partial<RoleFields>) {
  const { description, name, reason } = cleanFields(values);
  if (action === 'CREATE' || action === 'EDIT') {
    if (!name || [...name].length > 64) return 'name';
    if (!description || [...description].length > 500) return 'description';
  }
  const required = action === 'DISABLE' || action === 'ARCHIVE';
  if ((required && !reason) || [...reason].length > 500) return 'reason';
}

/** 审核数字必须完整有效。归档还需要所有引用为零。 */
export function validImpact(action: RoleAction, impact: ImpactValues) {
  const counts = [impact.members, impact.rules, impact.tasks];
  if (!/^\d+$/.test(impact.guardVersion ?? '')) return false;
  if (!counts.every((value) => /^\d+$/.test(value ?? ''))) return false;
  return action !== 'ARCHIVE' || counts.every((value) => value === '0');
}
