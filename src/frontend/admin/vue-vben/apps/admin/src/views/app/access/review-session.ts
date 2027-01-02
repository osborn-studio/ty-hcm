// 两种待核清单共用的读取和办理。切换账套、失权或关闭后，旧请求的结果一律作废。
import type { SelectedEpoch } from './epoch';

import { confirmedEpoch, sameSelection } from './epoch';

/** 一次请求发出时的选账和页面代次。 */
export interface Ticket {
  epoch: SelectedEpoch; // 选账代次
  seq: number; // 页面代次
}

/** 一次读取的结果。 */
export interface Listing<Item> {
  items: Item[]; // 这一页的内容
  pending?: number; // 待核数量，没有给时入口数量不变
  size?: number; // 当前视图的总数
}

/** 失败后怎么办：清屏、留在原处修改、重读清单、只能按原请求重试。 */
export interface Verdict {
  issue: string; // 提示的文案键
  next: 'clear' | 'edit' | 'reload' | 'retry'; // 接下来怎么办
}

// 一次办理，网络中断后只能原样重发。
type Command = (() => Promise<unknown>) | undefined;

/** 请求层抛出服务端错误体，断网时没有数字状态码。登录失效已由请求层处理，只留下标记。 */
export function status(error: unknown) {
  const rejected = error as {
    __handledByAuthInterceptor?: boolean;
    code?: number;
  } | null;
  return rejected?.__handledByAuthInterceptor ? 401 : Number(rejected?.code);
}

/** 只认当前登录和账套的一段操作。清空后，之前发出的请求都不再接收。 */
export abstract class GuardedSession {
  private sequence = 0; // 关闭或重读后丢弃迟到的结果
  busy = false; // 正在提交
  issue = ''; // 提示的文案键
  loading = false; // 正在读取

  // 请求返回后先核对代次，切换账套时清空页面。
  protected accepts(ticket: Ticket) {
    if (ticket.seq !== this.sequence) return false;
    if (sameSelection(ticket.epoch)) return true;
    this.clear('switched');
    return false;
  }

  // 清空旧内容后取得本次操作的代次。
  protected begin(): Ticket | undefined {
    const epoch = confirmedEpoch();
    this.clear(epoch ? '' : 'switched');
    return epoch ? { epoch, seq: this.sequence } : undefined;
  }

  // 清掉子类自己取到的资料。
  protected abstract wipe(): void;

  /** 作废全部在途请求并清掉页面内容。 */
  clear(issue = '') {
    this.sequence++;
    this.busy = false;
    this.loading = false;
    this.issue = issue;
    this.wipe();
  }
}

/** 入口和抽屉共用一个会话，入口只问数量，打开抽屉才读取内容。 */
export abstract class ReviewSession<Item, Row> extends GuardedSession {
  private command: Command; // 等待重试的原请求
  private source?: Ticket; // 当前清单所属的代次
  handled = false; // 本次打开后办结过申请
  ready = false; // 清单已经读到，空着就是真的没有
  rows: Row[] = []; // 可以显示的清单
  size = 0; // 当前视图的总数
  total = 0; // 未处理的申请数
  visible = false; // 服务端允许查看

  // 没有单独写明原因的失败，按状态码处理。
  protected judge(error: unknown): Verdict {
    const code = status(error);
    if (code === 401 || code === 403) return { issue: 'denied', next: 'clear' };
    if (code === 404 || code === 409 || code === 410)
      return { issue: 'changed', next: 'reload' };
    if (code === 400 || code === 422) return { issue: 'invalid', next: 'edit' };
    return { issue: 'retry', next: 'retry' };
  }

  // 向服务端读取。counting 为真时只问数量。
  protected abstract read(counting: boolean): Promise<Listing<Item>>;

  // 换成可以显示的内容。
  protected abstract show(
    items: Item[],
    epoch: SelectedEpoch,
  ): Promise<Row[]> | Row[];

  // 同一时刻只提交一次。等待重试时忽略新内容，原样重发上次的请求。
  protected async submit(next: () => Promise<unknown>) {
    const ticket = this.source;
    if (this.busy || !ticket || !this.accepts(ticket)) return false;
    const command = this.command ?? next;
    this.command = command;
    this.busy = true;
    this.issue = '';
    // 只有服务端明确答复才算办结，其余交给失败处理。
    try {
      await command();
    } catch (error) {
      if (this.accepts(ticket)) await this.reject(error);
      return false;
    }
    if (!this.accepts(ticket)) return false;
    this.handled = true;
    await this.open();
    return true;
  }

  // 入口和数量保留，清单和等待重试的请求清掉。
  protected wipe() {
    this.command = undefined;
    this.source = undefined;
    this.ready = false;
    this.rows = [];
  }

  // 读取清单并更新数量，失败时按权限决定是否保留入口。
  private async list(ticket: Ticket, counting: boolean) {
    try {
      const { items, pending, size } = await this.read(counting);
      if (!this.accepts(ticket)) return;
      this.visible = true;
      this.size = size ?? items.length;
      this.total = pending ?? this.total;
      return items;
    } catch (error) {
      if (!this.accepts(ticket)) return;
      const refused = [401, 403, 404].includes(status(error));
      // 无权时撤下入口。其他故障沿用上次结果，从未确认过权限就继续隐藏。
      if (refused) this.visible = false;
      this.total = 0;
      this.clear(refused ? 'denied' : 'failed');
    }
  }

  // 失权清屏，内容变化时重读，填写有误退回修改，其余只能按原请求重试。
  private async reject(error: unknown) {
    const { issue, next } = this.judge(error);
    if (next === 'clear') return this.clear(issue);
    if (next === 'reload') {
      if (await this.open()) this.issue = issue;
      return;
    }
    this.busy = false;
    if (next === 'edit') this.command = undefined;
    this.issue = issue;
  }

  /** 入口只核对权限和数量，不读取内容。 */
  async count() {
    const ticket = this.begin();
    if (ticket) await this.list(ticket, true);
  }

  /** 读取清单，返回是否读到最新内容。 */
  async open() {
    const ticket = this.begin();
    if (!ticket) return false;
    this.loading = true;
    const items = await this.list(ticket, false);
    if (!items) return false;
    const rows = await this.show(items, ticket.epoch);
    // 名称返回前切换或关闭时，不回填任何内容。
    if (!this.accepts(ticket)) return false;
    this.rows = rows;
    this.source = ticket;
    this.ready = true;
    this.loading = false;
    return true;
  }

  /** 从入口进来，回到最初的视图再读取。 */
  start() {
    return this.open();
  }
}
