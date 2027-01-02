// 角色改前改后的写法，只用于说明，不参与提交。
import type { RoleAction } from './role-form';

import type { HcmRole } from '#/api';

import { $t } from '@vben/locales';

// 启停和归档后的状态，和服务端的目标状态一致。
const nextState: Partial<Record<RoleAction, string>> = {
  ARCHIVE: 'ARCHIVED',
  DISABLE: 'DISABLED',
  ENABLE: 'ENABLED',
};

/** 编辑只列真的改过的字段。 */
function edited(row: HcmRole, next: HcmRole) {
  return (['name', 'description'] as const)
    .filter((key) => row[key] !== next[key])
    .map((key) => ({
      after: next[key],
      before: row[key],
      label: $t(`hcm.role.${key}`),
    }));
}

/** 启停和归档写状态，编辑写字段，新增没有改前内容。 */
export function roleChanges(action: RoleAction, row?: HcmRole, next?: HcmRole) {
  if (!row) return [];
  if (action === 'EDIT') return next ? edited(row, next) : [];
  const state = nextState[action];
  if (!state || !row.state) return [];
  return [
    {
      after: $t(`hcm.state.${state}`),
      before: $t(`hcm.state.${row.state}`),
      label: $t('hcm.role.status'),
    },
  ];
}
