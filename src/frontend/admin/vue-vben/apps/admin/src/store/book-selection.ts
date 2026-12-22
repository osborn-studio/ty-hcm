// 账套候选的状态归约，候选必须已由后端核准。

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
