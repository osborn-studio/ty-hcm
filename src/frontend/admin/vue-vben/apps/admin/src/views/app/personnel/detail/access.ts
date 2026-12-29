// 只在员工详情可见时核对授权版本，不保留人员资料和原件。
interface AccessWatch {
  check: () => Promise<string | undefined>; // 仅返回当前权限版本
  changed: () => void; // 版本变化，销毁详情并按当前选择重新读取
  failed: (error: unknown) => void; // 失权、定位过期或无法确认授权
  version?: string; // 初始详情的授权版本
}

// 每个打开的员工、每次切换的公司分别拥有独立的检查代次。
export class DetailAccess {
  // 旧版和空版都不能作为继续展示旧资料的授权依据。
  private readonly check = async () => {
    if (this.stopped || this.pending || document.hidden) return;
    clearTimeout(this.timer);
    this.pending = true;
    try {
      const current = await this.watch.check();
      if (this.stopped) return;
      if (!current) this.watch.failed(undefined);
      else if (current !== this.watch.version) this.watch.changed();
    } catch (error) {
      if (!this.stopped) this.watch.failed(error);
    } finally {
      this.pending = false;
      this.schedule();
    }
  };
  private pending = false; // 同时最多一笔版本请求
  private stopped = false; // 关闭后不再处理迟到结果

  private timer?: ReturnType<typeof setTimeout>; // 本次可见时段的下次检查

  // 隐藏期间不发请求，返回时不等下次定时。
  private readonly visibility = () => {
    clearTimeout(this.timer);
    if (!document.hidden) void this.check();
  };

  // 窗口重新激活立刻检查，首次打开沿用随详情返回的版本。
  constructor(private readonly watch: AccessWatch) {
    window.addEventListener('focus', this.check);
    document.addEventListener('visibilitychange', this.visibility);
    this.schedule();
  }

  // 从上一次响应结束开始计时，慢网络下不累计请求。
  private schedule() {
    if (!this.stopped && !document.hidden)
      this.timer = setTimeout(this.check, 5000);
  }

  // 关闭、切账、切换公司都不能再让旧请求触发读取。
  stop() {
    this.stopped = true;
    clearTimeout(this.timer);
    window.removeEventListener('focus', this.check);
    document.removeEventListener('visibilitychange', this.visibility);
  }
}
