// 从只读配置整理「现在的授权」和「会收回什么」，只用于说明，不参与提交。
import type { Draft } from './scope-form';

import type { HcmAllocationView, HcmScopeItem } from '#/api';

import { $t } from '@vben/locales';

import { joinNames, momentText } from './show';

/** 一条现有授权。 */
export interface CurrentGrant {
  /** 能做什么。 */
  can?: string;
  /** 业务日期首尾，没有限定就不显示。 */
  days?: string;
  /** 从什么时候，角色上限没有这一项。 */
  from?: string;
  /** 事项编号，只作列表键。 */
  key: string;
  /** 来自哪个角色。 */
  source?: string;
  /** 到什么时候。 */
  until: string;
  /** 能看谁。 */
  who: string;
}

/** 把对象编号换成名称，目录里没有的写没有读到。 */
function named(item: HcmScopeItem, ids: readonly string[]) {
  const names = new Map(item.objects?.map(({ id, name }) => [id, name]));
  return joinNames(ids.map((id) => names.get(id)));
}

/** 成员授权可以限定业务日期，角色上限没有这一项。 */
function days(item: HcmScopeItem, limit: boolean) {
  const { dateFrom: from, dateTo: until } = item;
  if (limit || !from || !until) return undefined;
  return $t('osAccess.hcm.adminRange', { from, until });
}

/** 成员列出全部已有授权，角色上限只列正在改的那一项。 */
export function currentGrants(
  view: HcmAllocationView,
  index = 0,
): CurrentGrant[] {
  const limit = !view.userId;
  return (view.items ?? []).flatMap((item, n) => {
    const ids = (limit ? item.limit : item.selected) ?? [];
    // 没有范围的事项不算一条授权，上限只看当前这一项。
    if (ids.length === 0 || (limit && n !== index)) return [];
    return [
      {
        can: item.name,
        days: days(item, limit),
        from: limit ? undefined : momentText(view.from),
        key: item.id ?? String(n),
        source: view.roleName,
        until: momentText(limit ? item.until : view.until),
        who: named(item, ids),
      },
    ];
  });
}

/** 原来有、草稿里取消勾选的范围，用来提前说明会收回什么。 */
export function removedChoices(view: HcmAllocationView, draft: Draft) {
  const limit = !view.userId;
  return (view.items ?? []).flatMap((item, n) => {
    // 草稿和配置按同样的顺序排列，所以用序号对应。
    if (limit && n !== draft.index) return [];
    const kept = new Set(draft.groups[n]?.ids);
    const gone = ((limit ? item.limit : item.selected) ?? []).filter(
      (id) => !kept.has(id),
    );
    if (gone.length === 0) return [];
    return [{ can: item.name, key: item.id ?? '', who: named(item, gone) }];
  });
}
