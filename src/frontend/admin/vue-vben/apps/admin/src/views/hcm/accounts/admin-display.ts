// 管理权限的改前改后写法，只用于说明，不参与提交。
import type { HcmAdminImpact, HcmAdminStatus } from '#/api';

import { $t } from '@vben/locales';

import { momentText } from '../allocations/show';

/** 一段管理时间。没有起点表示已经生效，没有终点的写没有记录。 */
function windowText(from?: string, until?: string): string {
  const end = momentText(until) || $t('os.none');
  return from
    ? $t('osAccess.hcm.adminRange', { from: momentText(from), until: end })
    : $t('osAccess.hcm.adminTo', { time: end });
}

/** 账号现在的全部管理时段，没有时段写没有。 */
function windowsText(view: HcmAdminStatus): string {
  const list = (view.windows ?? []).map((item) =>
    windowText(item.from, item.until),
  );
  return list.length > 0 ? list.join('\n') : $t('osAccess.hcm.adminNothing');
}

/** 结束管理权限的时刻，没有预约就是确认时。 */
function endText(from?: string): string {
  return from
    ? $t('osAccess.hcm.adminTo', { time: momentText(from) })
    : $t('osAccess.hcm.adminEndNow');
}

/** 新增的一段写完整起止，起点为空就是确认时生效。 */
function addedText(impact: HcmAdminImpact): string {
  return $t('osAccess.hcm.adminRange', {
    from: momentText(impact.from) || $t('hcm.scope.now'),
    until: momentText(impact.until) || $t('os.none'),
  });
}

/** 交接改的是自己的权限，撤销和增设改的是当前打开的账号。 */
export function adminChanges(view: HcmAdminStatus, impact: HcmAdminImpact) {
  if (impact.action === 'HANDOVER') {
    return [
      {
        after: endText(impact.from),
        before: windowText(undefined, view.actorUntil),
        label: $t('osAccess.hcm.adminYours'),
      },
    ];
  }
  // 名称依次取预览、详情里的姓名，最后用登录账号。
  const name = impact.personName || view.personName || view.username || '';
  const added = impact.action === 'ADD';
  return [
    {
      after: added ? addedText(impact) : endText(impact.from),
      before: windowsText(view),
      label: $t('osAccess.hcm.adminTheirs', { name }),
    },
  ];
}

/** 管理空档。服务端不给时刻就表示没有空档。 */
export function gapText(value?: string): string {
  return momentText(value) || $t('osAccess.hcm.adminNoGap');
}
