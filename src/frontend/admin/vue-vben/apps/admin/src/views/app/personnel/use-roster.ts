// 名册只保留当前获权响应，切账、失效、失败先清空。
import type {
  createPersonnelApi,
  RosterQuery,
} from '../../../api/composables/personnel';
import type { hcmservicev1_PersonnelRosterReply as Reply } from '../../../api/generated/hcm/admin/service/v1';

import { shallowReactive } from 'vue';

import {
  incompleteRoster,
  personnelFailure,
  rosterDeadline,
} from '../../../api/composables/personnel';
import { createBookFence } from '../../../store/book-selection';
import { forgetRoster } from './roster-context';

type Api = Pick<
  ReturnType<typeof createPersonnelApi>,
  'PersonnelCapabilities' | 'PersonnelRoster'
>;
interface State {
  data?: Reply; // 整页获权结果
  query?: RosterQuery; // 仅成功响应对应的条件
  status: string; // 展示状态
  until: number; // 下一次权限核验时刻
}

// 仅对脱敏分类给出提示。
function failureStatus(error: unknown) {
  const code = personnelFailure(error);
  if (code === 401 || code === 403 || code === 'cancelled') return 'denied';
  if (code === 409) return 'conflict';
  if (code === 429) return 'busy';
  return code === 'network' ? 'network' : 'error';
}

// 每个页面实例独立持有请求票据和定时器。
class Roster {
  private readonly fence = createBookFence(); // 拦截乱序结果
  private timer?: ReturnType<typeof setTimeout>; // 仅在当前页计时
  readonly state = shallowReactive<State>({ status: 'idle', until: 0 });
  constructor(
    private readonly api: Api, // 只读接口
    private readonly visible: () => boolean, // 当前菜单
    private readonly revoke: () => void, // 移除失效授权
  ) {}

  // 不记录请求载荷，清理后才通知失权。
  private fail(status: string) {
    this.dispose();
    forgetRoster();
    this.state.status = status;
    if (status === 'denied') this.revoke();
  }

  // 单次补读，旧票据不可续命或访问列表。
  private async inspect(ticket: number) {
    const reply = await this.api.PersonnelCapabilities();
    if (!this.live(ticket) || !incompleteRoster(reply.items)) return reply;
    forgetRoster();
    return this.api.PersonnelCapabilities();
  }

  // 当前票据才可修改界面。
  private live(ticket: number) {
    if (!this.fence.current(ticket)) return false;
    if (this.visible()) return true;
    this.fail('denied');
    return false;
  }

  // 不以当前行数代替服务端总数和分项计数。
  private publish(data: Reply, query: RosterQuery) {
    this.state.data = data;
    this.state.query = { ...query, snapshot: data.snapshot };
    this.state.status = data.items?.length ? 'ready' : 'empty';
  }

  // 失效时立即清空旧结果并按新的完整授权从首页重读。
  private schedule(until: number, query: RosterQuery) {
    this.state.until = until;
    this.timer = setTimeout(
      () => {
        if (Date.now() < until) return this.schedule(until, query);
        forgetRoster();
        void this.search({ ...query, snapshot: undefined, page: 1 });
      },
      Math.min(until - Date.now(), 2_147_483_647),
    );
  }

  // 取消定时器与旧请求，详情交接由独立上下文持有。
  dispose() {
    this.fence.invalidate();
    clearTimeout(this.timer);
    this.state.data = undefined;
    this.state.query = undefined;
    this.state.until = 0;
    this.state.status = 'idle';
  }

  // 翻页及重新检索都先验证能力。
  async search(query: RosterQuery) {
    this.dispose();
    if (!this.visible()) return this.fail('denied');
    const ticket = this.fence.capture();
    this.state.status = 'loading';
    try {
      const caps = await this.inspect(ticket);
      if (!this.live(ticket)) return;
      const until = rosterDeadline(caps.items);
      if (!until) return this.fail('denied');
      this.schedule(until, query);
      const data = await this.api.PersonnelRoster(query);
      if (this.live(ticket) && until > Date.now()) this.publish(data, query);
    } catch (error) {
      if (this.live(ticket)) this.fail(failureStatus(error));
    }
  }
}

// 外部提供当前会话判断，便于隔离验证。
export function createRoster(
  api: Api,
  visible: () => boolean,
  revoke: () => void,
) {
  return new Roster(api, visible, revoke);
}
