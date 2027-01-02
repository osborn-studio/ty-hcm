// 待核授权的读取和办理，名称只在打开抽屉时读取。
import type { SelectedEpoch } from './epoch';
import type { HoldView } from './hold-view';

import type {
  GrantHold,
  GrantHoldDecision,
} from '#/api/composables/grant-holds';

import {
  approveGrantHold,
  dropGrantHold,
  listGrantHolds,
} from '#/api/composables/grant-holds';

import { describeHold, readHoldSources } from './hold-view';
import { ReviewSession } from './review-session';

/** 待核授权的会话。 */
export class HoldSession extends ReviewSession<GrantHold, HoldView> {
  // 接口一次给出全部未处理的申请，数量就是条数。
  protected async read() {
    const items = await listGrantHolds();
    return { items, pending: items.length };
  }

  // 编号换成名称，缺名的由页面写明。
  protected async show(items: GrantHold[], epoch: SelectedEpoch) {
    const sources = await readHoldSources(items, epoch);
    return items.map((v) => describeHold(v, sources));
  }

  /** 核准后重新读取清单，返回是否办结。 */
  approve(input: GrantHoldDecision) {
    return this.submit(() => approveGrantHold(input));
  }

  /** 放弃后重新读取清单，返回是否办结。 */
  drop(id: string) {
    return this.submit(() => dropGrantHold(id));
  }
}
