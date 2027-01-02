// 授权几处界面共用的展示换算。只决定怎么写给人看，不参与任何权限判断。
import type {
  AccessOrigin,
  AccessPanel,
} from '#/api/composables/enterprise-access';

import { timeLabel } from './direct';

/** 同一来源给出的授权。一个角色一组，个人授权合成一组。 */
export interface OriginGroup {
  /** 分组用的键。角色带编号，个人授权不分编号。 */
  key: string;
  /** 来源名称，角色写角色名。 */
  label?: string;
  /** 这个来源给出的每一条授权。 */
  rows: AccessOrigin[];
  /** 来源类型，角色或个人。 */
  source?: string;
}

// 时间换算不出来时，原函数返回一条横线。别的页面还在用它，所以只在这里换成空值。
const MISSING = '—';

/** 账套当地时间。没有时间返回空值，由资料栏写「没有记录」。 */
export function timeText(value?: string, locale?: string, zone?: string) {
  const label = timeLabel(value, locale, zone);
  return label === MISSING ? '' : label;
}

/** 业务日期首尾。两头都没有返回空值，只缺一头时用传入的文字补上。 */
export function dayRange(from = '', to = '', none = '') {
  return from || to ? `${from || none} – ${to || none}` : '';
}

// 无状态事项由后端固定回填这个值，它不是业务状态。
const STATELESS = 'STATELESS';
// 有状态案例只给目录标识符，没有展示名。
const IDENTIFIER = /^[\w.-]+$/u;

/** 单据状态。只有编码时写传入的提示，不把编码直接显示出来。 */
export function caseState(state: string | undefined, pending: string) {
  if (!state || state === STATELESS) return '';
  return IDENTIFIER.test(state) ? pending : state;
}

/** 按来源分组，一人有几个角色就分几组，顺序与返回一致。 */
export function originGroups(rows: readonly AccessOrigin[] = []) {
  const groups = new Map<string, OriginGroup>();
  for (const row of rows) {
    // 个人授权每条编号都不同，按编号分会散成很多组。
    const key =
      row.source === 'DIRECT' ? 'DIRECT' : `${row.source}:${row.sourceId}`;
    const group = groups.get(key);
    if (group) group.rows.push(row);
    else
      groups.set(key, {
        key,
        label: row.label,
        rows: [row],
        source: row.source,
      });
  }
  return [...groups.values()];
}

/** 同一事项、同一范围现在还有哪些来源，不含正在办理的这条个人授权。 */
export function otherOrigins(
  panel: AccessPanel,
  target: { itemId?: string; objectId?: string },
  recordId?: string,
) {
  if (!target.itemId || !target.objectId) return [];
  const rows = panel.current?.filter(
    (row) =>
      row.itemId === target.itemId &&
      row.objectId === target.objectId &&
      !(row.source === 'DIRECT' && row.sourceId === recordId),
  );
  return originGroups(rows);
}
