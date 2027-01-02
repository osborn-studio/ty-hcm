// 提交和退回共用的原因校验，以及员工、账号的显示文字。
import type { LinkEmployee } from '#/api/composables/person-links';

import { nextTick } from 'vue';

import { trimReason } from '../access/reason';

/** 去掉首尾空白后按字数核对，1 至 500 字才返回内容。 */
export function reasonText(value: string) {
  const text = trimReason(value);
  const size = [...text].length;
  return size > 0 && size <= 500 && !text.includes('\u0000') ? text : undefined;
}

/** 门店和岗位连成一行，都没有时返回空。 */
export function placeText(person?: LinkEmployee) {
  return [person?.store, person?.position].filter(Boolean).join(' · ');
}

/** 显示名和登录名。没有显示名时只写登录名。 */
export function accountText(name?: string, username?: string) {
  return name && username ? `${name}（${username}）` : name || username || '';
}

/** 把说明滚到看得见的地方。小屏上它可能在屏幕外，像点了没有反应。 */
export async function showAlert(root?: HTMLElement) {
  await nextTick();
  const alerts = root?.querySelectorAll('[role="alert"]') ?? [];
  [...alerts].at(-1)?.scrollIntoView?.({ block: 'center' });
}
