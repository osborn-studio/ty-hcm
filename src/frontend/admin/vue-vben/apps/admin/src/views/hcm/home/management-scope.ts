// 工作台的管理范围展示结果。
export interface ScopeView {
  // 唯一有效管理账套的名称，不满足展示条件时为空串。
  bookName: string;
  // 是否展示角色与权限入口。
  showRoles: boolean;
  // 受限说明的文案键。
  statusKey: string;
}

// 仅匹配服务端定义的状态，未知字符串一律回到受限说明。
const RESTRICTED_KEYS = new Map([
  ['SELECTION_REQUIRED', 'hcm.home.selectionRequired'],
  ['UNASSIGNED', 'hcm.home.unassigned'],
]);

/** 读取非空文本；空白或非字符串视为服务端未提供。 */
function readText(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}

/** 字段缺省或空串表示普通成员或旧版会话。 */
function isOrdinary(state: unknown): boolean {
  return state === null || state === undefined || state === '';
}

/** 按服务端管理范围状态得出工作台展示。状态只收紧展示，不授予界面能力。 */
export function resolveScopeView(
  state: unknown,
  bookName: unknown,
  granted: boolean,
): ScopeView {
  // 未分配或待选择时保留受限登录，不沿用旧菜单、功能码和名称。
  const statusKey =
    typeof state === 'string' ? RESTRICTED_KEYS.get(state) : undefined;
  if (statusKey) {
    return { bookName: '', showRoles: false, statusKey };
  }
  // 账套名称只在唯一有效范围且菜单与功能码齐备时展示。
  const name = state === 'ACTIVE' && granted ? readText(bookName) : '';
  // 普通成员沿用菜单和功能码判定；有效范围还须有账套名称，其余取值受限。
  const showRoles = granted && (isOrdinary(state) || name !== '');
  return { bookName: name, showRoles, statusKey: 'hcm.home.restricted' };
}
