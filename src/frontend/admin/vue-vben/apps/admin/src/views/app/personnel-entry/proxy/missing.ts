// 把已有校验给出的缺项整理成清单，只换成看得懂的话，不另定规则。
import { $t } from '@vben/locales';

import { entryLabel } from '#/views/app/my-entry/shared';

import { label } from '../presentation';

/** 一组缺项。 */
export interface MissingGroup {
  /** 组内逐条的字段、材料类别或说明。 */
  items: string[];
  /** 组名，对应词条。 */
  key: string;
}

/** 校验结果和当面核对的进度。 */
interface Missing {
  fields: string[]; // 没填的资料和没交的照片
  reason?: boolean; // 还没写无法登录的原因
  unchecked: string[]; // 还没请本人核对的项目
  unopened?: string[]; // 还没打开看过的原件
}

// 当面核对独有的证件有效期及持卡人，其余沿用本人填写页的名称。
export function itemLabel(key: string) {
  if (key === 'bank.holder') return label('bankHolder');
  if (key === 'identity.expiry') return label('expiry');
  if (key === 'reason') return label('loginReason');
  return entryLabel(key);
}

// 材料类别全是大写，字段名按前缀区分。
function groupOf(key: string) {
  if (/^[A-Z_]+$/.test(key)) return 'photos';
  if (key === 'phone') return 'contact';
  return key.startsWith('bank.') ? 'bank' : 'personal';
}

// 先列要填的四组，再列当面要做的事，没有缺的组不出现。
export function missingGroups(missing: Missing): MissingGroup[] {
  const { fields, reason, unchecked, unopened = [] } = missing;
  const filling = ['personal', 'contact', 'bank', 'photos'].map((key) => ({
    key,
    items: fields.filter((field) => groupOf(field) === key),
  }));
  return [
    ...filling,
    { key: 'open', items: unopened },
    { key: 'check', items: unchecked },
    { key: 'reason', items: reason ? ['reason'] : [] },
  ].filter((group) => group.items.length > 0);
}

// 一组的名称连在一起，要当面做的事前面写明是什么事。
function groupText(group: MissingGroup) {
  const items = group.items
    .map((item) => itemLabel(item))
    .join($t('osEntry.proxy.comma'));
  if (!['check', 'open', 'reason'].includes(group.key)) return items;
  return $t('osEntry.proxy.todo', {
    group: $t(`osEntry.proxy.${group.key}`),
    items,
  });
}

// 一句话说清缺几项、是哪几项，没有缺项时不说话。
export function leftText(groups: MissingGroup[]) {
  const count = groups.reduce((sum, group) => sum + group.items.length, 0);
  if (count === 0) return '';
  const items = groups
    .map((group) => groupText(group))
    .join($t('osEntry.proxy.semi'));
  return $t('osEntry.proxy.leftText', { n: count, items });
}
