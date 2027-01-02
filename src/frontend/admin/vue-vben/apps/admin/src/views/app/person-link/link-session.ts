// 待核对应的读取和办理。每个失败原因单独说明，页面内容只来自最近一次读取。
import type { Listing, Verdict } from '../access/review-session';

import type { LinkView, PersonLink } from '#/api/composables/person-links';

import {
  approveLink,
  linkReason,
  listLinks,
  returnLink,
  withdrawLink,
} from '#/api/composables/person-links';

import { ReviewSession } from '../access/review-session';

/** 每页几份申请。 */
export const PAGE_SIZE = 20;
// 失去资格的清屏。
const LOST = new Set(['PERSON_LINK_FORBIDDEN', 'SESSION_INVALID']);
// 可以改了再交的留在原处，其余都说明清单已经过期。
const KEPT = new Set([
  'PERSON_LINK_INVALID',
  'PERSON_LINK_NAME',
  'PERSON_LINK_UNAVAILABLE',
]);

/** 待核对应的会话。 */
export class LinkSession extends ReviewSession<PersonLink, PersonLink> {
  page = 1; // 当前页
  view: LinkView = 'OPEN'; // 当前视图

  // 有原因的按原因处理，没有的沿用共用规则。
  protected override judge(error: unknown): Verdict {
    const reason = linkReason(error);
    if (!reason) return super.judge(error);
    const issue = `reason.${reason}`;
    if (LOST.has(reason)) return { issue, next: 'clear' };
    return { issue, next: KEPT.has(reason) ? 'edit' : 'reload' };
  }

  // 入口只问待核数量。已处理的总数不算进入口。
  protected async read(counting: boolean): Promise<Listing<PersonLink>> {
    if (counting) {
      const { total } = await listLinks({ page: 1, pageSize: 1, view: 'OPEN' });
      return { items: [], pending: Number(total ?? 0) };
    }
    const { page, view } = this;
    const result = await listLinks({ page, pageSize: PAGE_SIZE, view });
    const size = Number(result.total ?? 0);
    // 最后一页办空后回到还有内容的一页。
    const last = Math.max(1, Math.ceil(size / PAGE_SIZE));
    if (page > last) {
      this.page = last;
      return this.read(false);
    }
    const pending = view === 'OPEN' ? size : undefined;
    return { items: result.items ?? [], pending, size };
  }

  // 接口已经给出可以显示的内容，不再换算。
  protected show(items: PersonLink[]) {
    return items;
  }

  /** 通过，带回看到的版本。返回是否办成。 */
  approve(row: PersonLink, acceptNameDifference: boolean) {
    const { id = '', revision = '' } = row;
    return this.submit(() =>
      approveLink({ acceptNameDifference, id, revision }),
    );
  }

  /** 切换视图，从第一页开始。 */
  look(view: LinkView) {
    this.view = view;
    return this.turn(1);
  }

  /** 退回并写明原因。返回是否办成。 */
  return(row: PersonLink, reason: string) {
    return this.submit(() => returnLink({ id: row.id ?? '', reason }));
  }

  /** 从入口进来总是先看待核。 */
  override start() {
    return this.look('OPEN');
  }

  /** 翻页。 */
  turn(page: number) {
    this.page = page;
    return this.open();
  }

  /** 撤回自己提交的申请。返回是否办成。 */
  withdraw(row: PersonLink) {
    return this.submit(() => withdrawLink(row.id ?? ''));
  }
}
