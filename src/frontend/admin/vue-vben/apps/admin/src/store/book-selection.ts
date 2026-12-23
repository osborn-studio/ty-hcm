// 账套候选的状态归约，候选必须已由后端核准。
import type { BookOption } from '#/api/generated/hcm/hcm/service/v1';

// 页面、恢复复核及拒选回读按同一规则过滤候选。
export function available(rows: BookOption[] = []) {
  const items = new Map<string, BookOption>();
  for (const row of rows) {
    if (row.id && /^[1-9]\d*$/.test(row.id) && row.name) items.set(row.id, row);
  }
  return [...items.values()];
}

// 仅输出固定原因，不记录候选、请求或本地存储原文。
function conflict(reason: string) {
  console.error('[选账] 契约异常', reason);
  return 'conflict' as const;
}

/** 账套选择结果。 */
interface BookState {
  /** 当前选中的账套，受限或待选时为空。 */
  bookId: string;
  /** 受限、已就绪或待选状态。 */
  mode: 'limited' | 'ready' | 'select';
}

/** 按有效候选和原选择计算账套状态。 */
export function bookState(
  ids: string[],
  selected: string,
  mustReselect: boolean,
): BookState {
  // 仅保留无前导零的正十进制编号，字符串去重可避免大整数精度损失。
  const candidates = [...new Set(ids.filter((id) => /^[1-9]\d*$/.test(id)))];
  // 没有有效候选时禁止进入账套业务。
  if (candidates.length === 0) {
    return { mode: 'limited', bookId: '' };
  }
  // 强制重选和原选中失效都清空选择，不因唯一候选而直达。
  if (mustReselect || (selected !== '' && !candidates.includes(selected))) {
    return { mode: 'select', bookId: '' };
  }
  // 保留仍然有效的原选中。
  if (selected !== '') {
    return { mode: 'ready', bookId: selected };
  }
  // 未选中时仅唯一候选可直达。
  return candidates.length === 1
    ? { mode: 'ready', bookId: candidates[0] ?? '' }
    : { mode: 'select', bookId: '' };
}

/** 为一次账套会话创建彼此隔离的响应票据栅栏。 */
export function createBookFence() {
  // 最新票据只存在于当前闭包中。
  let ticket = 0;
  // 显式失效后拒绝最近一次捕获的票据。
  let active = false;
  return {
    /** 捕获新票据，并使此前响应失效。 */
    capture(): number {
      ticket += 1;
      active = true;
      return ticket;
    },
    /** 使当前票据失效。 */
    invalidate(): void {
      active = false;
    },
    /** 仅接受当前有效票据。 */
    current(value: number): boolean {
      return active && value === ticket;
    },
  };
}

// 登录内的选择记录只限制进入，不能代替服务端授权。
interface ChoiceRecord {
  current: string; // 已核实的选择
  manual: boolean; // 待选被中断或拒绝
  expired: boolean; // 以前选过的账套已确定失效
}

// 以登录和选择代次隔离，不保存候选名单或凭据。
export class ChoiceHistory {
  private state?: ChoiceRecord = { current: '', manual: false, expired: false };

  // 无存储键时仅在当前会话实例中使用。
  constructor(readonly key = '') {}

  // 切换窗口、续期和刷新后从同一代次重新读取。
  private read() {
    if (!this.key) return this.state;
    const raw = localStorage.getItem(this.key);
    if (!raw) return;
    // 缺失或损坏时必须限制访问。
    let item: ChoiceRecord;
    try {
      item = JSON.parse(raw);
    } catch {
      console.error('[选账] 选择历史解析失败');
      return;
    }
    if (
      typeof item?.current === 'string' &&
      typeof item.manual === 'boolean' &&
      typeof item.expired === 'boolean'
    )
      return item;
  }

  // 同一窗口重复读取不会重写其他窗口的记录。
  private save(next: ChoiceRecord) {
    if (this.key) localStorage.setItem(this.key, JSON.stringify(next));
    this.state = next;
  }

  // 已选必须与本代次的确认证据一致。
  private selected(prior: ChoiceRecord, id: string) {
    if (prior.expired || (prior.manual && !prior.current))
      return conflict('未确认却返回已选');
    if (prior.current && prior.current !== id)
      return conflict('已选值与本代次不一致');
    if (!prior.current || prior.manual) this.start(id);
    return 'active' as const;
  }

  // 退出登录清除历史，丢失历史时不能推断为首次进入。
  clear() {
    this.state = undefined;
    if (this.key) localStorage.removeItem(this.key);
  }

  // 首登由服务端直接选中时，同一代次的窗口共用这一条核实记录。
  confirmed() {
    const prior = this.read();
    return prior && !prior.expired && !prior.manual
      ? prior.current || undefined
      : undefined;
  }

  // 已选过账的身份必须通过真实重选标志才能切到另一个候选。
  decide(ids: string[], selected: string, required: boolean, force: boolean) {
    const prior = this.read();
    if (!prior) return conflict('选择历史缺失或损坏');
    if (selected) {
      if (required || !ids.includes(selected))
        return conflict('已选值与重选标志或候选矛盾');
      return this.selected(prior, selected);
    }
    // 正常首登和未中断待选保留唯一候选直达。
    if (prior.current && !required) {
      if (
        prior.expired ||
        !ids.includes(prior.current) ||
        (!force && !prior.manual)
      )
        return conflict('原选择失效但缺少重选标志');
      // 拒选后原账仍在列表中，只允许手动继续。
      if (force) this.save({ ...prior, manual: true });
      return 'manual';
    }
    if (prior.current && !prior.expired) this.save({ ...prior, expired: true });
    if (required || force || ids.length === 0) this.interrupt();
    return required || force || prior.manual ? 'manual' : 'auto';
  }

  // 未选中时的中断必须保留到本人明确确认。
  interrupt() {
    const prior = this.read();
    if (prior && !prior.current && !prior.manual)
      this.save({ ...prior, manual: true });
  }

  // 只在登录或确认事务真正成功后建立新代次。
  start(current = '') {
    this.save({ current, manual: false, expired: false });
  }
}
