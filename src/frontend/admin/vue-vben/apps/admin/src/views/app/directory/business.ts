// 从已获准的目录行构造旧业务组件的只读选择条件，禁止伪造管理范围。
import type { Resource, Row } from './model';

import type { HcmRole } from '#/api';

// 菜单权限、通用维护和人事管理资格各自核验。
export function businessEntry(kind: Resource, codes: string[]) {
  if (!codes.includes('hcm:directory:workspace')) return false;
  if (kind === 'user') return codes.includes('hcm:account:manage');
  // 选账后共享上限必须通过业务模板预览发布。账号独立范围仍走原入口。
  if (codes.includes('hcm:books:enabled')) return false;
  return kind === 'role' && codes.includes('hcm:role:manage');
}

// 仅把已启用的业务角色传给上限编辑器，实际版本和允许项由服务端回读。
export function suitableRole(row: Row): Partial<HcmRole> | undefined {
  if (
    !row.id ||
    !row.code ||
    row.code === 'platform:admin' ||
    row.status !== 'ON'
  )
    return;
  return { id: row.id, code: row.code, name: row.name, state: 'ENABLED' };
}

// 岗位保存单独识别人事占用，其他资源和版本冲突沿用通用提示。
export function directoryConflictKey(kind: Resource, error: unknown) {
  const reason = (error as { reason?: string } | undefined)?.reason;
  return kind === 'position' && reason === 'DIRECTORY_PERSONNEL_IN_USE'
    ? 'personnelInUse'
    : 'conflict';
}

// 仅指定原因可展示后台按权裁剪的业务摘要。缺摘要时提示先核实人事单据。
export function directoryConflict(
  kind: Resource,
  error: unknown,
  label: (key: string) => string,
) {
  const key = directoryConflictKey(kind, error);
  const message = (error as { message?: unknown } | undefined)?.message;
  return key === 'personnelInUse' &&
    typeof message === 'string' &&
    message.trim()
    ? message.trim()
    : label(key);
}

// 保存失败时给人看的话。服务器出错的内部说明不展示，校验说明照后台给的写。
export function saveFailure(
  kind: Resource,
  error: unknown,
  label: (key: string) => string,
) {
  const { code, message } = (error ?? {}) as {
    code?: number;
    message?: string;
  };
  if (code === 409) return directoryConflict(kind, error, label);
  return (Number(code) >= 500 ? '' : message) || label('error');
}
