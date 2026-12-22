// 账号预览有时限。确认只保留当前操作和票据，凭据始终留在编辑阶段。
interface Intent {
  /** 目标账号，新建用零。 */
  id?: number;
  /** 已选择的动作。 */
  action?: string;
  /** 原请求标识。 */
  requestKey?: string;
}

interface Preview {
  /** 服务端复核的动作。 */
  action?: string;
  /** 已验证的正整数配置版本。 */
  guardVersion?: string;
  /** 不透明预览票据。 */
  ticket?: string;
}

/** 预览返回不完整时不显示可提交的按钮。 */
export function freezeAccount(
  input: Intent,
  preview: Preview,
  now = Date.now(),
) {
  const { action, id, requestKey } = input;
  const { ticket, guardVersion } = preview;
  if (
    !action ||
    !requestKey ||
    id === undefined ||
    !ticket ||
    preview.action !== action ||
    !/^[1-9]\d*$/.test(guardVersion ?? '')
  )
    return;
  return {
    command: Object.freeze({ action, id, requestKey, ticket }),
    expiresAt: now + 10 * 60_000,
  };
}

/** 本地过期时主动要求重新预览，服务端仍独立复验。 */
export function stillCurrent(
  review: ReturnType<typeof freezeAccount>,
  now = Date.now(),
) {
  return !!review && review.expiresAt > now;
}

/** 仅允许用户管理页的三项筛选值。 */
export function normalizeFilter(fields?: Record<string, unknown>) {
  const { query, status, roleId } = fields ?? {};
  const roleValid =
    typeof roleId === 'number' &&
    Number.isInteger(roleId) &&
    roleId > 0 &&
    roleId <= 4_294_967_295;
  return {
    query: typeof query === 'string' ? query.trim() : undefined,
    roleId: roleValid ? roleId : undefined,
    status: status === 'NORMAL' || status === 'DISABLED' ? status : undefined,
  };
}
