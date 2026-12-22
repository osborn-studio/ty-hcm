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
