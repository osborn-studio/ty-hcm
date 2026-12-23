// 同源登录的非敏感版本指针。业务身份和账套权限始终由服务器确认。
import { ChoiceHistory } from '../store/book-selection';

interface Epoch {
  book?: string; // 本次核实的选择
  conflict?: boolean; // 拒选后无法核实原选择，跨页仅允许复核或退出
  login: string; // 每次登录唯一
  choice: string; // 选账版本，切回原账也改变
  rotation: string; // 续期版本
  pending: boolean; // 已发出切换请求
}

// 每页独立保存最后采纳的代次，仅共享失效依据。
export class BookEpoch {
  private local?: Epoch; // 当前文档绑定版本
  private owner = false; // 只有发起页可以接收本次选择回执

  // 持久化键与应用命名空间一致。
  constructor(readonly key: string) {
    this.sync();
  }

  // 存储不可用或损坏时拒绝沿用旧授权。
  private read(): Epoch | undefined {
    try {
      const raw = localStorage.getItem(this.key);
      if (!raw) return;
      const data = JSON.parse(raw); // 字段齐全才采纳旧版本
      if (
        data?.login &&
        data.choice &&
        data.rotation &&
        typeof data.pending === 'boolean'
      )
        return data;
    } catch {
      console.error('[选账] 无法读取会话版本');
    }
    return undefined;
  }

  // 只写非敏感版本，不另存令牌或申请内容。
  private save(next: Epoch) {
    localStorage.setItem(this.key, JSON.stringify(next));
    this.local = next;
  }

  // 只用来区分已更换登录和丢失版本，不能据此建立登录。
  available() {
    return Boolean(this.read());
  }

  // 切换前冻结，保留原代次以便核实失败后继续编辑。
  begin() {
    if (!this.local || this.changed() !== 'same') throw new Error('账套已变化');
    this.save({ ...this.local, book: this.capture()?.book, pending: true });
    this.owner = true;
  }

  // 复核矛盾后释放发起权，拒选回调不能继续读写或自动采纳候选。
  block() {
    if (!this.local?.pending || !this.current()) return;
    this.save({ ...this.local, conflict: true });
    this.owner = false;
  }

  // 请求发出时捕获不可变的版本。
  capture() {
    // 首登时登录回执还没有账套。只采纳本代次 GET 已核实的选择，不改写其他页的版本。
    if (this.local && !this.local.book) {
      const book = this.history().confirmed();
      if (book) this.local = { ...this.local, book };
    }
    return this.local;
  }

  // 跨窗口比较版本，不因账套编号相同而放行。
  changed() {
    const next = this.read();
    if (!next && !this.local) return 'same';
    if (!next || next.login !== this.local?.login) return 'lost';
    if (this.local.pending && !next.pending && !this.owner) return 'selection';
    if (next.choice !== this.local.choice) return 'selection';
    if (next.pending) return 'pending';
    return next.rotation === this.local.rotation ? 'same' : 'refresh';
  }

  // 退出只针对本页当时的登录、选择和凭据。另一窗口的新登录不能被旧按钮清除。
  conflict() {
    const next = this.read();
    if (
      next?.pending &&
      next.conflict &&
      next.login === this.local?.login &&
      next.choice === this.local.choice &&
      next.rotation === this.local.rotation
    )
      return next;
  }

  // 切账本人可接收该次回执，其他标签在途请求不准回填。
  current(sent = this.local) {
    if (
      sent?.choice !== this.local?.choice ||
      sent?.rotation !== this.local?.rotation
    )
      return false;
    const state = this.changed();
    return (
      state === 'same' || (state === 'pending' && this.owner && !!sent?.pending)
    );
  }

  // 退出与复核串行。请求前和回执后都核验共享版本，网络失败仍可退出本地。
  async exitConflict(signOut: () => Promise<unknown>, clear: () => void) {
    await navigator.locks.request(this.key, async () => {
      const blocked = this.conflict();
      if (!blocked) return;
      this.local = blocked;
      this.owner = true;
      try {
        await signOut();
      } catch {
        console.error('[选账] 未能确认服务端退出');
      } finally {
        if (this.conflict()) {
          clear();
          this.logout();
        }
        this.owner = false;
      }
    });
  }

  // 只有持有当前事务的窗口可以发布切账结果。
  finish(book?: string) {
    if (!this.local?.pending || !this.current()) throw new Error('选择已失效');
    this.owner = false;
    const old = this.history();
    this.save({
      ...this.local,
      book,
      choice: crypto.randomUUID(),
      rotation: crypto.randomUUID(),
      pending: false,
    });
    // 选择成功后原代次的等待标志才可释放。
    this.history().start(book);
    old.clear();
  }

  // 只让同一登录、同一选账代次共享中断标志，续期不改变它。
  history() {
    const current = this.local;
    return new ChoiceHistory(
      `${this.key}-history-${current?.login}-${current?.choice}`,
    );
  }

  // 仅登录成功时建立新的关联。
  login() {
    this.save({
      login: crypto.randomUUID(),
      choice: crypto.randomUUID(),
      rotation: crypto.randomUUID(),
      pending: false,
    });
    this.history().start();
  }

  // 注销仅清理本次登录。
  logout() {
    if (this.local && this.current()) {
      this.history().clear();
      localStorage.removeItem(this.key);
    }
    this.local = undefined;
  }

  // 原页已中断时等选账事务结束，只有当前凭据可以复核，不得再次选择。
  async recover(check: () => Promise<void>) {
    await navigator.locks.request(this.key, async () => {
      if (this.changed() !== 'pending' || !this.local?.pending) return;
      this.owner = true;
      try {
        await check();
      } finally {
        this.owner = false;
      }
    });
  }

  // 退出只核对登录和选择：同次登录的凭据续期只轮换 rotation，不能让同一登录的退出漏清。
  // 另一窗口已换登录或选账时返回假，共享版本已不存在时同样视为可清。
  release(sent = this.local) {
    const next = this.read();
    if (next && (next.login !== sent?.login || next.choice !== sent.choice))
      return false;
    this.local = next;
    this.logout();
    return true;
  }

  // 失败时只恢复自己的原选择。
  resume() {
    if (this.local?.pending && this.current())
      this.save({ ...this.local, conflict: undefined, pending: false });
    this.owner = false;
  }

  // 服务明确撤回原选择。先写重选依据，再发布失效版本，旧文档不能继续访问业务。
  retire() {
    if (!this.local?.pending || !this.current()) throw new Error('选择已失效');
    const old = this.history();
    const choice = crypto.randomUUID();
    const next = new ChoiceHistory(
      `${this.key}-history-${this.local.login}-${choice}`,
    );
    next.start(this.local.book);
    next.decide([], '', true, false);
    this.owner = false;
    // 旧文档保留旧代次，直至销毁期间也不能用新代次发起请求。
    const previous = this.local;
    this.save({
      ...previous,
      book: undefined,
      choice,
      conflict: undefined,
      pending: false,
    });
    this.local = { ...previous, pending: false };
    old.clear();
  }

  // 同次登录续期不作选账变更。
  rotate() {
    if (this.local && this.changed() === 'same')
      this.save({ ...this.local, rotation: crypto.randomUUID() });
  }

  // 切账和续期串行，排队期间版本变化即放弃，不用新凭据重发。
  async run<T>(execute: () => Promise<T>) {
    const sent = this.capture();
    return navigator.locks.request(this.key, async () => {
      if (!this.current(sent) || sent?.pending) throw new Error('选择已失效');
      return execute();
    });
  }

  // 在认证仓库回读后采纳新的版本。
  sync() {
    this.local = this.read();
  }
}

// 同一源的登录仓库只有一个当前指针，登录代次区分不同身份。
export const bookEpoch = new BookEpoch(
  `${import.meta.env.VITE_APP_NAMESPACE}-${import.meta.env.VITE_APP_VERSION}-${import.meta.env.PROD ? 'prod' : 'dev'}-book-generation`,
);
